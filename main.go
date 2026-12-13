package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

const schema = `CREATE TABLE IF NOT EXISTS prices (
 id BIGINT NOT NULL,
 name TEXT NOT NULL,
 category TEXT NOT NULL,
 price NUMERIC NOT NULL,
 create_date DATE NOT NULL
)`

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	dsn := &url.URL{Scheme: "postgres", User: url.UserPassword(env("POSTGRES_USER", "validator"), env("POSTGRES_PASSWORD", "val1dat0r")), Host: net.JoinHostPort(env("POSTGRES_HOST", "localhost"), env("POSTGRES_PORT", "5432")), Path: "/" + env("POSTGRES_DB", "project-sem-1")}
	query := dsn.Query()
	query.Set("sslmode", env("POSTGRES_SSLMODE", "disable"))
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("postgres", dsn.String())
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v0/prices", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			importPrices(db, w, r)
		case http.MethodGet:
			exportPrices(db, w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	server := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Print("listening on :8080")
	log.Fatal(server.ListenAndServe())
}

func importPrices(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	var source io.Reader = r.Body
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, "invalid multipart upload", http.StatusBadRequest)
			return
		}
		defer r.MultipartForm.RemoveAll()
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "file field is required", http.StatusBadRequest)
			return
		}
		defer file.Close()
		source = file
	}
	data, err := io.ReadAll(source)
	if err != nil {
		http.Error(w, "cannot read archive", http.StatusBadRequest)
		return
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		http.Error(w, "invalid ZIP archive", http.StatusBadRequest)
		return
	}
	// The supplied tests upload test_data.csv; the assignment uses data.csv.
	var entry *zip.File
	for _, file := range archive.File {
		if !file.FileInfo().IsDir() && strings.HasSuffix(file.Name, ".csv") {
			if entry == nil || path.Base(file.Name) == "data.csv" {
				entry = file
			}
		}
	}
	if entry == nil {
		http.Error(w, "CSV file is missing", http.StatusBadRequest)
		return
	}
	file, err := entry.Open()
	if err != nil {
		http.Error(w, "cannot open CSV", http.StatusBadRequest)
		return
	}
	defer file.Close()
	reader := csv.NewReader(io.LimitReader(file, (128<<20)+1))
	header, err := reader.Read()
	if err != nil {
		http.Error(w, "CSV header is missing", http.StatusBadRequest)
		return
	}
	columns := make(map[string]int)
	for i, name := range header {
		columns[strings.TrimPrefix(strings.TrimSpace(name), "\ufeff")] = i
	}
	fields := []string{"id", "name", "category", "price", "create_date"}
	for _, field := range fields {
		if _, ok := columns[field]; !ok {
			http.Error(w, "missing CSV column: "+field, http.StatusBadRequest)
			return
		}
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(r.Context(), `INSERT INTO prices (id,name,category,price,create_date) VALUES ($1,$2,$3,$4,$5)`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer stmt.Close()
	count := 0
	categories := make(map[string]bool)
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			http.Error(w, "invalid CSV record", http.StatusBadRequest)
			return
		}
		values := make([]any, len(fields))
		for i, field := range fields {
			values[i] = record[columns[field]]
		}
		if _, err := stmt.ExecContext(r.Context(), values...); err != nil {
			log.Printf("import: %v", err)
			http.Error(w, "cannot import CSV record", http.StatusBadRequest)
			return
		}
		count++
		categories[record[columns["category"]]] = true
	}
	var total string
	if err := tx.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(price),0)::text FROM prices`).Scan(&total); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(struct {
		Items      int         `json:"total_items"`
		Categories int         `json:"total_categories"`
		Price      json.Number `json:"total_price"`
	}{count, len(categories), json.Number(total)}); err != nil {
		log.Print(err)
	}
}

func exportPrices(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	rows, err := db.QueryContext(r.Context(), `SELECT id,name,category,price,TO_CHAR(create_date,'YYYY-MM-DD') FROM prices ORDER BY id,create_date,name,category,price`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	file, err := archive.Create("data.csv")
	if err != nil {
		serverError(w, err)
		return
	}
	writer := csv.NewWriter(file)
	if err := writer.Write([]string{"id", "name", "category", "price", "create_date"}); err != nil {
		serverError(w, err)
		return
	}
	for rows.Next() {
		record := make([]string, 5)
		if err := rows.Scan(&record[0], &record[1], &record[2], &record[3], &record[4]); err != nil {
			serverError(w, err)
			return
		}
		if err := writer.Write(record); err != nil {
			serverError(w, err)
			return
		}
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		serverError(w, err)
		return
	}
	if err := archive.Close(); err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="prices.zip"`)
	w.Header().Set("Content-Length", fmt.Sprint(buffer.Len()))
	if _, err := w.Write(buffer.Bytes()); err != nil {
		log.Print(err)
	}
}

func serverError(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

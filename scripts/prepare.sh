#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
command -v go >/dev/null || { echo 'Install Go 1.23.3 or newer.' >&2; exit 1; }
if ! command -v psql >/dev/null; then
    if command -v apt-get >/dev/null; then
        sudo apt-get update
        sudo apt-get install -y postgresql postgresql-client
    else
        echo 'Install PostgreSQL and add psql to PATH (macOS: brew install postgresql@17).' >&2
        exit 1
    fi
fi
go mod download
export POSTGRES_HOST="${POSTGRES_HOST:-localhost}"
export POSTGRES_PORT="${POSTGRES_PORT:-5432}"
export POSTGRES_DB="${POSTGRES_DB:-project-sem-1}"
export POSTGRES_USER="${POSTGRES_USER:-validator}"
export POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-val1dat0r}"
export PGPASSWORD="$POSTGRES_PASSWORD"
export PGCONNECT_TIMEOUT=5
if ! psql -h "$POSTGRES_HOST" -p "$POSTGRES_PORT" -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SELECT 1' >/dev/null 2>&1; then
    # Bootstrap the default local database with the local PostgreSQL administrator.
    if [[ "$POSTGRES_HOST" != localhost || "$POSTGRES_PORT" != 5432 || "$POSTGRES_USER" != validator || "$POSTGRES_DB" != project-sem-1 || "$POSTGRES_PASSWORD" != val1dat0r ]]; then
        echo 'Configured database is unavailable; provision it before running prepare.sh.' >&2
        exit 1
    fi
    if command -v systemctl >/dev/null; then
        sudo systemctl start postgresql
    fi
    admin=(psql -d postgres -v ON_ERROR_STOP=1)
    if [[ "$(uname -s)" == Linux ]]; then
        admin=(sudo -u postgres psql -d postgres -v ON_ERROR_STOP=1)
    fi
    "${admin[@]}" <<'SQL'
SELECT 'CREATE ROLE validator LOGIN PASSWORD ''val1dat0r'''
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'validator')\gexec
ALTER ROLE validator LOGIN PASSWORD 'val1dat0r';
SELECT 'CREATE DATABASE "project-sem-1" OWNER validator'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'project-sem-1')\gexec
SQL
fi
psql -h "$POSTGRES_HOST" -p "$POSTGRES_PORT" -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 <<'SQL'
CREATE TABLE IF NOT EXISTS prices (
    id BIGINT NOT NULL,
    name TEXT NOT NULL,
    category TEXT NOT NULL,
    price NUMERIC NOT NULL,
    create_date DATE NOT NULL
);
SQL
echo 'Dependencies and database are ready.'

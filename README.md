# Финальный проект первого семестра

Простой уровень: HTTP API на Go для импорта цен из ZIP и выгрузки всех записей в ZIP. Используются стандартные библиотеки Go (`net/http`, `archive/zip`, `encoding/csv`, `database/sql`), драйвер `lib/pq`, PostgreSQL и Bash. Автотесты и GitHub Actions из шаблона не изменены.

## Требования

Linux или macOS, Go 1.23.3 или новее, PostgreSQL 15 или новее, Bash, curl, zip и unzip. Для тестов нужен клиент psql. Сервер использует порт 8080, PostgreSQL — 5432.

На Ubuntu зависимости можно установить через `sudo apt-get install postgresql postgresql-client curl zip unzip` (Go устанавливается отдельно). На macOS: `brew install go postgresql@17`, затем `brew services start postgresql@17`; каталог PostgreSQL `bin` должен быть в PATH.

## Подготовка и запуск

Выполняйте команды из корня репозитория:

```bash
bash scripts/prepare.sh
bash scripts/run.sh
bash scripts/tests.sh 1
```

`prepare.sh` скачивает Go-модули и создаёт таблицу. Если локальная БД ещё не подготовлена, скрипт создаёт пользователя `validator` с паролем `val1dat0r` и базу `project-sem-1` через локального администратора PostgreSQL. На Linux для этого используется `sudo -u postgres`; при отсутствии psql скрипт устанавливает PostgreSQL через apt-get. На macOS PostgreSQL нужно предварительно установить и запустить командой выше. Существующие данные не удаляются.

Стандартная конфигурация: `POSTGRES_HOST=localhost`, `POSTGRES_PORT=5432`, `POSTGRES_USER=validator`, `POSTGRES_PASSWORD=val1dat0r`, `POSTGRES_DB=project-sem-1`, `POSTGRES_SSLMODE=disable`. Эти переменные можно переопределить для сервера и prepare.sh; пользовательская БД должна быть создана заранее. Исходный tests.sh использует стандартные параметры.

`run.sh` собирает приложение в `.run/prices`, запускает в фоне и ожидает готовности HTTP API. Лог находится в `.run/server.log`, PID — в `.run/server.pid`. Для остановки:

```bash
kill "$(cat .run/server.pid)"
```

Для запуска на переднем плане после подготовки БД: `go run .`.

## API

### POST /api/v0/prices

Загрузка ZIP с CSV в теле запроса:

```bash
curl --fail-with-body -H 'Content-Type: application/zip' \
  --data-binary @sample_data.zip http://localhost:8080/api/v0/prices
```

Также поддерживается загрузка multipart, используемая автотестами:

```bash
curl --fail-with-body -F 'file=@sample_data.zip' http://localhost:8080/api/v0/prices
```

Архив содержит `data.csv` с заголовком `id,name,category,price,create_date`. Для совместимости с исходными тестами принимается и другое имя CSV. Столбцы распознаются по заголовку, дата имеет формат `YYYY-MM-DD`, цена — десятичное число с точкой. Пример строки:

```csv
id,name,category,price,create_date
1,iPhone 13,Electronics,799.99,2024-01-01
```

Ответ HTTP 200:

```json
{"total_items":1,"total_categories":1,"total_price":799.99}
```

`total_items` — количество строк текущего импорта; `total_categories` — количество различных категорий в нём; `total_price` — сумма цен всех записей БД после импорта. Записи добавляются построчно в одной транзакции. Повторный импорт добавляет строки повторно: проверка дубликатов для простого уровня не требуется. Некорректный архив или CSV возвращает HTTP 400, ошибка БД — HTTP 500. Лимит тела запроса — 64 МиБ.

### GET /api/v0/prices

```bash
curl --fail http://localhost:8080/api/v0/prices -o /tmp/prices.zip
unzip -p /tmp/prices.zip data.csv
```

Ответ HTTP 200 с `Content-Type: application/zip`: ZIP с файлом `data.csv`, содержащим заголовок и все записи БД. CSV экранируется стандартным CSV-кодировщиком; даты возвращаются в формате `YYYY-MM-DD`. Параметры фильтрации на простом уровне не используются. Другие методы возвращают HTTP 405.

## Проверки

`bash scripts/tests.sh 1` запускает исходные API-тесты простого уровня и проверяет PostgreSQL. Сервер должен быть запущен. Тест добавляет данные в БД, поэтому при повторных запусках количество записей увеличивается.

```bash
go test ./...
go vet ./...
bash -n scripts/prepare.sh scripts/run.sh scripts/tests.sh
```

Исходный workflow `.github/workflows/go_check.yaml` поднимает PostgreSQL, выполняет подготовку и запуск, затем проверяет уровни. Успешного прохождения простого уровня достаточно для успешного workflow. Проверка уровней 2 и 3 не является целью этой реализации.

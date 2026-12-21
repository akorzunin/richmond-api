# richmond-api

Backend for richmond app from <https://github.com/Lokrand/richmond>

## Run dev server at localhost:8080

```bash
go run main.go
```

build binaryyyy

```bash
go build -o ./build/richmond-api
```

### Run tests

```bash
go install github.com/rakyll/gotest@latest
gotest ./... -v
```

### Run DB and s3 in docker

```bash
AUTH_USER=admin AUTH_PASS=admin docker compose -f ./deploy/compose.yaml up -d rustfs postgres
```

### Neurocats

Apply migrations `010_neurocats.sql` and `011_neurocats_queue_limit.sql` with the other migrations. Generate a separate `AI_WORKER_TOKEN` (`openssl rand -hex 32`) and set it in the API process and the `../richmond-ai` worker's `.env`. For Workstation, set the `AI_WORKER_TOKEN` secret in the `main` GitHub environment and deploy. Without it the worker routes reject all requests. Never put this secret in the SPA.

The worker polls `/api/v1/neurocats/worker/poll` over HTTPS. Only the owning account can enqueue gallery photos or retrieve results. Each account can have up to three queued or running jobs, regardless of worker availability. History keeps all active jobs and the most recent finished jobs, up to 12 total. Private JPEGs (up to 1 MiB each) live in PostgreSQL. Removing a source photo removes its jobs. To run the queue integration test, set `MOOD_TEST_DATABASE_URL` to a migrated disposable database and run `go test ./internal/api/neurocats`.

### Backfill image variants

After enabling image optimization, run the one-shot backfill. It downloads each
legacy original, uploads preview and thumbnail objects, then updates the DB
only after both uploads succeed. It is safe to rerun; completed files are
skipped.

```bash
go run ./cmd/backfill-images
```

## OpenAPI Docs

Install Dependencies

```bash
go mod download
go install github.com/air-verse/air@latest
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
go install github.com/pressly/goose/v3/cmd/goose@latest
```

After adding/modifying endpoints, regenerate the OpenAPI spec:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g cmd/main.go --parseDependency --parseInternal
```

This generates:

- `docs/swagger.json` - Swagger 2.0 spec
- `docs/docs.go` - Go bindings (don't edit manually)

Docs at:
<http://localhost:8080/swagger/index.html>

## Migrations ans sqlc

Generate sqlc

```bash
sqlc generate
```

Run migrations locally

```bash
GOOSE_DRIVER=postgres GOOSE_DBSTRING=postgres://admin:admin@localhost:9903/main GOOSE_MIGRATION_DIR=./internal/db/schema goose up
```

Run migrations on host

```bash
GOOSE_DRIVER=postgres GOOSE_DBSTRING=postgres://${AUTH_USER}:${AUTH_PASS}@localhost:9903/main GOOSE_MIGRATION_DIR=./internal/db/schema ~/go/bin/goose up
```

### Promote an administrator

After the user has registered, run this with database access:

```sql
UPDATE users SET is_admin = TRUE WHERE user_name = 'admin@example.com';
```

Administrators can update or delete any cat or post. To revoke access, set `is_admin` to `FALSE`.

## License

MIT

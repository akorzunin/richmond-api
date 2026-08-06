# richmond-api

Backend for richmond app from <https://github.com/Lokrand/richmond>

## Run dev server at localhost:8080

```bash
go run main.go
```

build binary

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
go install github.com/swaggo/swag/v2/cmd/swag@latest
go install github.com/air-verse/air@latest
go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest
go install github.com/pressly/goose/v3/cmd/goose@latest
```

After adding/modifying endpoints, regenerate the OpenAPI spec:

```bash
swag init -g cmd/main.go --parseDependency --parseInternal
```

This generates:

- `docs/swagger.json` - OpenAPI 3.1 spec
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

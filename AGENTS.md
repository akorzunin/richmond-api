# Repository Guidelines

## Project Structure & Module Organization

- `cmd/` contains executable entry points, including the API server, S3 utility, and image backfill command.
- `internal/api/` contains HTTP handlers and middleware, organized by feature (`auth`, `cat`, `file`, `post`, `user`, etc.).
- `internal/db/` contains sqlc-generated Go code, handwritten SQL in `query/`, and PostgreSQL migrations in `schema/`.
- `internal/s3/` and `internal/config/` provide storage and application configuration services.
- `tests/` holds shared mocks and media fixtures; feature tests generally live beside their implementation as `*_test.go`.
- `docs/` contains generated OpenAPI output. Deployment files are in `deploy/`.

## Build, Test, and Development Commands

Use the Taskfile for repeatable workflows:

- `task setup` installs tools and prepares Go modules.
- `task dev` starts PostgreSQL and RustFS with Docker Compose, then runs the Air development server.
- `task test` runs `gotest ./... -v -cover`; `task coverage` also writes `coverage.out`.
- `task lint` runs prek hooks; `task` runs lint followed by tests.
- `task generate` regenerates sqlc and Swagger artifacts.
- `task migrate` applies local Goose migrations.
- For a simple build, use `go build -o ./build/richmond-api ./cmd/main.go`.

## Coding Style & Naming Conventions

Write idiomatic Go and run `gofmt` (or `prek run --all-files`) before committing. Use tabs as produced by `gofmt`, mixedCaps for Go identifiers, and lowercase package names. Keep handlers and tests grouped by feature. Treat `internal/db/*.sql.go` and `docs/*` as generated files; change their SQL or annotations, then regenerate them.

## Testing Guidelines

Use Go's standard testing package with `gotest`/`go test`. Name tests `TestThing` and files `*_test.go`. Reuse mocks and fixtures from `tests/`; add focused tests for new handlers, storage behavior, and error paths. Run `task test` before opening a pull request.

## Commit & Pull Request Guidelines

Recent commits use short, imperative, Conventional Commit-style subjects such as `fix(post): ...`, `feat(auth): ...`, and `ci: ...`. Keep commits focused and mention the affected area. Pull requests should explain the behavior change, link a related issue when one exists, note migrations or generated artifacts, and include relevant API examples or screenshots for endpoint/documentation changes. Ensure lint and tests pass in CI.

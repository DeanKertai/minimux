# ThinMux

A very thin, zero-dependency wrapper around Go's `net/http.ServeMux` that adds
Gin-style ergonomics:

- Routing with groups
- Middleware without ugly chaining
- Per-request KV store

The standard library does everything else.

## Development

```sh
make tools  # install the pinned golangci-lint (once)
make lint   # gofmt, tidy, vet, golangci-lint, govulncheck
make test   # tests with coverage
make check  # lint + test
make help   # list all targets
```

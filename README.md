# MiniMux

[![CI](https://github.com/DeanKertai/minimux/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/DeanKertai/minimux/actions/workflows/ci.yml)

A very thin, zero-dependency wrapper around Go's `net/http.ServeMux` that adds
Gin-style ergonomics:

- Routing with groups
- Middleware without ugly chaining
- Per-request KV store

The standard library does everything else.

## Example Usage

```go
r := minimux.New()
r.Use(middleware.Recovery()) // github.com/DeanKertai/minimux/middleware

api := r.Group("/api", authMiddleware)
api.GET("/users/{id}", func(c *minimux.Context) {
    c.JSON(http.StatusOK, map[string]string{"id": c.Param("id"), "user": c.GetString("user")})
})

srv := &http.Server{Addr: ":8080", Handler: r, ReadHeaderTimeout: 5 * time.Second}
log.Fatal(srv.ListenAndServe())
```

## Development

```sh
make tools  # install linting tools (once)
make lint   # gofmt, tidy, vet, golangci-lint, govulncheck
make test   # tests with coverage
make check  # lint + test
make help   # list all targets
```

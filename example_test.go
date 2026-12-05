package minimux_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/middleware"
)

func Example() {
	r := minimux.New()
	r.Use(middleware.Recovery())

	// Middleware that stores a per-request value.
	auth := func(c *minimux.Context) {
		if c.Request.Header.Get("Authorization") != "Bearer secret" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.SetString("user", "ada")
		c.Next()
	}

	api := r.Group("/api", auth)
	api.GET("/users/{id}", func(c *minimux.Context) {
		_ = c.JSON(http.StatusOK, map[string]string{
			"id":        c.Param("id"),
			"requester": c.GetString("user"),
		})
	})

	req := httptest.NewRequest(http.MethodGet, "/api/users/42", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	fmt.Println(rec.Code, rec.Body.String())

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/users/42", nil))
	fmt.Println(rec.Code)

	// Output:
	// 200 {"id":"42","requester":"ada"}
	// 401
}

func ExampleCors() {
	r := minimux.New()
	r.Use(middleware.Cors(middleware.CorsConfig{
		AllowOrigins:     []string{"https://app.example.com"},
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowHeaders:     []string{"Origin", "Content-Length", "Content-Type"},
		ExposeHeaders:    []string{"Content-Length", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	r.GET("/data", func(c *minimux.Context) {
		_ = c.JSON(http.StatusOK, map[string]string{"hello": "world"})
	})

	// A preflight (OPTIONS) request is answered by the middleware itself: the
	// handler never runs, and the response is a 204 with the CORS headers.
	preflight := httptest.NewRequest(http.MethodOptions, "/data", nil)
	preflight.Header.Set("Origin", "https://app.example.com")
	preflight.Header.Set("Access-Control-Request-Method", http.MethodGet)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, preflight)
	fmt.Println(rec.Code)
	fmt.Println(rec.Header().Get("Access-Control-Allow-Origin"))
	fmt.Println(rec.Header().Get("Access-Control-Allow-Methods"))
	fmt.Println(rec.Header().Get("Access-Control-Max-Age"))

	// An actual request runs the handler and carries the CORS headers too.
	req := httptest.NewRequest(http.MethodGet, "/data", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	fmt.Println(rec.Code, rec.Body.String())
	fmt.Println(rec.Header().Get("Access-Control-Allow-Origin"))
	fmt.Println(rec.Header().Get("Access-Control-Expose-Headers"))

	// Output:
	// 204
	// https://app.example.com
	// GET,POST,OPTIONS
	// 43200
	// 200 {"hello":"world"}
	// https://app.example.com
	// Content-Length,Content-Type
}

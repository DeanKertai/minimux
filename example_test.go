package minimux_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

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

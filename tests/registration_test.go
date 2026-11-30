package tests

import (
	"net/http"
	"testing"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/internal/testutil"
)

func TestRegistrationPanics(t *testing.T) {
	r := minimux.New()
	r.GET("/dup", text("x"))

	cases := map[string]struct {
		want string
		fn   func()
	}{
		"no leading slash": {"must begin with '/'", func() { r.GET("x", text("")) }},
		"group no slash":   {"must begin with '/'", func() { r.Group("api") }},
		"dot dot":          {"must not contain", func() { r.Group("/api").GET("/../x", text("")) }},
		"dot":              {"must not contain", func() { r.GET("/./x", text("")) }},
		"space":            {"invalid character", func() { r.GET("/a b", text("")) }},
		"query":            {"invalid character", func() { r.GET("/a?b", text("")) }},
		"control":          {"invalid character", func() { r.GET("/a\nb", text("")) }},
		"no handlers":      {"no handlers", func() { r.GET("/none") }},
		"nil handler":      {"nil handler", func() { r.GET("/nil", nil) }},
		"nil middleware":   {"nil handler", func() { minimux.New().Use(nil) }},
		"nil group mw":     {"nil handler", func() { r.Group("/g", nil) }},
		"bad method":       {"invalid HTTP method", func() { r.Handle("GE T", "/m", text("")) }},
		"empty method":     {"invalid HTTP method", func() { r.Handle("", "/m", text("")) }},
		"duplicate":        {"conflicts", func() { r.GET("/dup", text("")) }},
		"empty wildcard":   {"wildcard", func() { r.GET("/u/{}", text("")) }},
		"catch-all middle": {"wildcard", func() { r.GET("/a/{rest...}/b", text("")) }},
		"bad go wildcard":  {"bad wildcard", func() { r.GET("/u/{a-b}", text("")) }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { testutil.ExpectPanic(t, tc.want, tc.fn) })
	}

	// A failed registration must not leave the router in a broken state.
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/dup"), http.StatusOK, "x")
}

func TestGinSyntaxIsLiteral(t *testing.T) {
	// Gin wildcard syntax is not interpreted; it is part of the literal path.
	r := minimux.New()
	r.GET("/u/:id", text("colon"))
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/u/:id"), http.StatusOK, "colon")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/u/1"), http.StatusNotFound, "")
}

func TestUseAfterRoutesPanics(t *testing.T) {
	noop := func(c *minimux.Context) {}

	r := minimux.New()
	api := r.Group("/api")
	v1 := api.Group("/v1")
	other := r.Group("/other")
	v1.GET("/x", text("x"))

	testutil.ExpectPanic(t, "after routes", func() { v1.Use(noop) })
	testutil.ExpectPanic(t, "after routes", func() { api.Use(noop) }) // ancestor
	testutil.ExpectPanic(t, "after routes", func() { r.Use(noop) })   // global

	// Unrelated groups and fresh sub-groups are still configurable.
	other.Use(noop)
	api.Group("/v2").Use(noop)
}

func TestConcurrentRegistrationAndServing(t *testing.T) {
	r := minimux.New()
	r.GET("/base", text("base"))

	done := make(chan struct{})
	go func() {
		defer close(done)
		g := r.Group("/dyn")
		for i := range 100 {
			g.GET("/r"+string(rune('a'+i%26))+string(rune('a'+i/26)), text("dyn"))
		}
	}()
	for range 200 {
		testutil.Serve(t, r, "GET", "/base")
		testutil.Serve(t, r, "GET", "/missing")
	}
	<-done
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/dyn/raa"), http.StatusOK, "dyn")
}

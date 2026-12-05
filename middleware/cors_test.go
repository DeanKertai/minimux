package middleware

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/internal/testutil"
)

func corsTestConfig() CorsConfig {
	return CorsConfig{
		AllowOrigins:     []string{"https://frontend.test"},
		AllowMethods:     []string{http.MethodGet, http.MethodPost},
		AllowHeaders:     []string{"Origin", "Content-Length", "Content-Type"},
		ExposeHeaders:    []string{"Content-Length", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}
}

// corsRouter builds a router with the Cors middleware installed globally and a
// single GET route that records whether its handler ran.
func corsRouter(t *testing.T, cfg CorsConfig) (*minimux.Engine, *bool) {
	t.Helper()
	ran := new(bool)
	r := minimux.New()
	r.Use(Cors(cfg))
	r.GET("/data", func(c *minimux.Context) {
		*ran = true
		_ = c.String(http.StatusOK, "ok")
	})
	return r, ran
}

// corsRequest performs a request against r with the given headers.
func corsRequest(t *testing.T, r *minimux.Engine, method string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/data", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestCorsPreflight(t *testing.T) {
	r, ran := corsRouter(t, corsTestConfig())
	rec := corsRequest(t, r, http.MethodOptions, map[string]string{
		"Origin":                        "https://frontend.test",
		"Access-Control-Request-Method": http.MethodGet,
	})

	testutil.AssertResponse(t, rec, http.StatusNoContent, "")
	if *ran {
		t.Error("handler ran during a preflight request")
	}
	for header, want := range map[string]string{
		"Access-Control-Allow-Origin":      "https://frontend.test",
		"Access-Control-Allow-Methods":     "GET,POST",
		"Access-Control-Allow-Headers":     "Origin,Content-Length,Content-Type",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Max-Age":           "43200",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	wantVary := []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"}
	if got := rec.Header().Values("Vary"); !slices.Equal(got, wantVary) {
		t.Errorf("Vary = %v, want %v", got, wantVary)
	}
}

func TestCorsActualRequest(t *testing.T) {
	r, ran := corsRouter(t, corsTestConfig())
	rec := corsRequest(t, r, http.MethodGet, map[string]string{"Origin": "https://frontend.test"})

	testutil.AssertResponse(t, rec, http.StatusOK, "ok")
	if !*ran {
		t.Error("handler did not run for an actual CORS request")
	}
	for header, want := range map[string]string{
		"Access-Control-Allow-Origin":      "https://frontend.test",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Expose-Headers":    "Content-Length,Content-Type",
		"Vary":                             "Origin",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestCorsDisallowedOrigin(t *testing.T) {
	r, ran := corsRouter(t, corsTestConfig())
	rec := corsRequest(t, r, http.MethodGet, map[string]string{"Origin": "https://evil.test"})

	testutil.AssertResponse(t, rec, http.StatusForbidden, "")
	if *ran {
		t.Error("handler ran for a disallowed origin")
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin should be empty, got %q", got)
	}
}

func TestCorsNoOriginPassesThrough(t *testing.T) {
	r, ran := corsRouter(t, corsTestConfig())
	rec := corsRequest(t, r, http.MethodGet, nil)

	testutil.AssertResponse(t, rec, http.StatusOK, "ok")
	if !*ran {
		t.Error("handler did not run for a non-CORS request")
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("unexpected Access-Control-Allow-Origin %q", got)
	}
}

func TestCorsSameOriginPassesThrough(t *testing.T) {
	// httptest.NewRequest defaults the Host to example.com, so an Origin of
	// http://example.com is a same-origin request and must be left untouched.
	r, ran := corsRouter(t, corsTestConfig())
	rec := corsRequest(t, r, http.MethodGet, map[string]string{"Origin": "http://example.com"})

	testutil.AssertResponse(t, rec, http.StatusOK, "ok")
	if !*ran {
		t.Error("handler did not run for a same-origin request")
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("unexpected Access-Control-Allow-Origin %q", got)
	}
}

func TestCorsSameOriginRequiresMatchingScheme(t *testing.T) {
	// httptest.NewRequest sets Request.TLS when the target is an https URL.
	cases := []struct {
		name     string
		target   string
		origin   string
		wantCode int
		wantRan  bool
	}{
		{"http origin on http request", "http://example.com/data", "http://example.com", http.StatusOK, true},
		{"https origin on https request", "https://example.com/data", "https://example.com", http.StatusOK, true},
		{"https origin on http request", "http://example.com/data", "https://example.com", http.StatusForbidden, false},
		{"http origin on https request", "https://example.com/data", "http://example.com", http.StatusForbidden, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, ran := corsRouter(t, corsTestConfig())
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantCode)
			}
			if *ran != tc.wantRan {
				t.Errorf("handler ran = %v, want %v", *ran, tc.wantRan)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("unexpected Access-Control-Allow-Origin %q", got)
			}
		})
	}
}

func TestCorsVaryOriginOnEveryResponse(t *testing.T) {
	wildcard := CorsConfig{AllowAllOrigins: true}
	cases := []struct {
		name     string
		cfg      CorsConfig
		method   string
		origin   string
		wantVary []string
	}{
		{"no origin", corsTestConfig(), http.MethodGet, "", []string{"Origin"}},
		{"same origin", corsTestConfig(), http.MethodGet, "http://example.com", []string{"Origin"}},
		{"disallowed origin", corsTestConfig(), http.MethodGet, "https://evil.test", []string{"Origin"}},
		{"allowed origin", corsTestConfig(), http.MethodGet, "https://frontend.test", []string{"Origin"}},
		{"wildcard no origin", wildcard, http.MethodGet, "", []string{"Origin"}},
		{"wildcard with origin", wildcard, http.MethodGet, "https://anything.test", []string{"Origin"}},
		{"wildcard preflight", wildcard, http.MethodOptions, "https://anything.test", []string{"Origin"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := corsRouter(t, tc.cfg)
			var headers map[string]string
			if tc.origin != "" {
				headers = map[string]string{"Origin": tc.origin}
			}
			rec := corsRequest(t, r, tc.method, headers)
			if got := rec.Header().Values("Vary"); !slices.Equal(got, tc.wantVary) {
				t.Errorf("Vary = %v, want %v", got, tc.wantVary)
			}
		})
	}
}

func TestCorsAllowAllOrigins(t *testing.T) {
	r, _ := corsRouter(t, CorsConfig{AllowOrigins: []string{"*"}})
	rec := corsRequest(t, r, http.MethodGet, map[string]string{"Origin": "https://anything.test"})

	testutil.AssertResponse(t, rec, http.StatusOK, "ok")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
	}
}

func TestCorsAllowOriginFunc(t *testing.T) {
	cfg := CorsConfig{AllowOriginFunc: func(origin string) bool { return origin == "https://ok.test" }}
	r, _ := corsRouter(t, cfg)

	rec := corsRequest(t, r, http.MethodGet, map[string]string{"Origin": "https://ok.test"})
	testutil.AssertResponse(t, rec, http.StatusOK, "ok")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://ok.test" {
		t.Errorf("Access-Control-Allow-Origin = %q", got)
	}

	rec = corsRequest(t, r, http.MethodGet, map[string]string{"Origin": "https://no.test"})
	testutil.AssertResponse(t, rec, http.StatusForbidden, "")
}

func TestCorsInvalidConfigPanics(t *testing.T) {
	cases := map[string]CorsConfig{
		"no origins":                      {},
		"allow all and origins":           {AllowAllOrigins: true, AllowOrigins: []string{"https://example.com"}},
		"allow all and func":              {AllowAllOrigins: true, AllowOriginFunc: func(string) bool { return true }},
		"origin without schema":           {AllowOrigins: []string{"example.com"}},
		"allow all and credentials":       {AllowAllOrigins: true, AllowCredentials: true},
		"wildcard origin and credentials": {AllowOrigins: []string{"*"}, AllowCredentials: true},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.ExpectPanic(t, "CorsConfig", func() { Cors(cfg) })
		})
	}
}

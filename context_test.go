package minimux

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/DeanKertai/minimux/internal/testutil"
)

func newTestContext() *Context {
	return newContext(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), nil, "", false, 1)
}

func TestClientIP(t *testing.T) {
	tests := []struct {
		name       string
		trustProxy bool
		hops       int
		remoteAddr string
		xForward   string
		want       string
	}{
		{"remote addr only", false, 1, "192.0.2.1:1234", "", "192.0.2.1"},
		{"xff ignored when untrusted", false, 1, "192.0.2.1:1234", "203.0.113.9", "192.0.2.1"},
		{"xff used when trusted", true, 1, "192.0.2.1:1234", "203.0.113.9", "203.0.113.9"},
		{"right-most xff entry used", true, 1, "192.0.2.1:1234", "203.0.113.9, 198.51.100.7, 192.0.2.5", "192.0.2.5"},
		{"spoofed left entries ignored", true, 1, "192.0.2.1:1234", "1.2.3.4, 203.0.113.9", "203.0.113.9"},
		{"xff whitespace trimmed", true, 1, "192.0.2.1:1234", "  198.51.100.7 , 203.0.113.9 ", "203.0.113.9"},
		{"invalid last xff falls back", true, 1, "192.0.2.1:1234", "198.51.100.7, unknown", "192.0.2.1"},
		{"empty xff falls back", true, 1, "192.0.2.1:1234", "", "192.0.2.1"},
		{"ipv6 remote addr", false, 1, "[2001:db8::1]:1234", "", "2001:db8::1"},
		{"ipv6 xff trusted", true, 1, "192.0.2.1:1234", "2001:db8::1", "2001:db8::1"},
		{"remote addr without port", false, 1, "192.0.2.1", "", "192.0.2.1"},
		{"empty remote addr", false, 1, "", "", ""},
		{"two hops use second from right", true, 2, "192.0.2.1:1234", "9.9.9.9, 203.0.113.9, 192.0.2.5", "203.0.113.9"},
		{"two hops ignore spoofed left entries", true, 2, "192.0.2.1:1234", "1.2.3.4, 9.9.9.9, 203.0.113.9, 192.0.2.5", "203.0.113.9"},
		{"hops exceed entries falls back", true, 2, "192.0.2.1:1234", "203.0.113.9", "192.0.2.1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tc.remoteAddr
			if tc.xForward != "" {
				req.Header.Set("X-Forwarded-For", tc.xForward)
			}
			c := newContext(httptest.NewRecorder(), req, nil, "", tc.trustProxy, tc.hops)
			if got := c.ClientIP(); got != tc.want {
				t.Errorf("ClientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSetTrustProxyDefaultsOffAndChains(t *testing.T) {
	r := New()
	if r.trustProxy.Load() {
		t.Error("trust proxy should default to false")
	}
	if got := r.SetTrustProxy(true); got != r {
		t.Error("SetTrustProxy should return the Engine for chaining")
	}
	if !r.trustProxy.Load() {
		t.Error("trust proxy should be enabled after SetTrustProxy(true)")
	}
	r.SetTrustProxy(false)
	if r.trustProxy.Load() {
		t.Error("trust proxy should be disabled after SetTrustProxy(false)")
	}
}

func TestSetTrustedProxyHopsDefaultsToOneAndChains(t *testing.T) {
	r := New()
	if got := r.trustedProxyHops.Load(); got != 1 {
		t.Errorf("trusted proxy hops default = %d, want 1", got)
	}
	if got := r.SetTrustedProxyHops(3); got != r {
		t.Error("SetTrustedProxyHops should return the Engine for chaining")
	}
	if got := r.trustedProxyHops.Load(); got != 3 {
		t.Errorf("trusted proxy hops = %d, want 3", got)
	}
	testutil.ExpectPanic(t, "n >= 1", func() { r.SetTrustedProxyHops(0) })
}

func TestKeysTypedAccessors(t *testing.T) {
	c := newTestContext()
	c.SetString("s", "value")
	c.SetInt("i", 42)
	c.SetFloat64("f", 1.5)
	c.SetBool("b", true)

	if c.GetString("s") != "value" || c.GetInt("i") != 42 ||
		c.GetFloat64("f") != 1.5 || !c.GetBool("b") {
		t.Error("typed getters returned wrong values")
	}

	// Missing keys and type mismatches return zero values (no panic).
	if c.GetString("missing") != "" || c.GetString("i") != "" ||
		c.GetInt("s") != 0 || c.GetFloat64("i") != 0 || c.GetBool("s") {
		t.Error("expected zero values for missing/mismatched keys")
	}
}

func TestKeysGenericAndRaw(t *testing.T) {
	type user struct{ Name string }
	c := newTestContext()

	if _, ok := c.Get("u"); ok {
		t.Error("Get on empty store reported existence")
	}
	c.Delete("u") // must not panic on nil map

	c.Set("u", &user{Name: "ada"})
	if u, ok := GetAs[*user](c, "u"); !ok || u.Name != "ada" {
		t.Errorf("GetAs = %v, %v", u, ok)
	}
	if _, ok := GetAs[string](c, "u"); ok {
		t.Error("GetAs with wrong type reported ok")
	}
	if _, ok := GetAs[string](c, "nope"); ok {
		t.Error("GetAs on missing key reported ok")
	}

	c.Set("nil", nil)
	if v, ok := c.Get("nil"); !ok || v != nil {
		t.Error("explicit nil value should exist")
	}

	c.Delete("u")
	if _, ok := c.Get("u"); ok {
		t.Error("key still present after Delete")
	}
}

func TestKeysConcurrentAccess(t *testing.T) {
	c := newTestContext()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.SetInt("n", i)
			_ = c.GetInt("n")
			c.Delete("other")
		}()
	}
	wg.Wait()
}

func TestKeysArePerRequest(t *testing.T) {
	r := New()
	r.GET("/set", func(c *Context) { c.SetString("leak", "yes"); c.Status(http.StatusOK) })
	r.GET("/get", func(c *Context) { _ = c.String(http.StatusOK, c.GetString("leak")) })

	testutil.Serve(t, r, "GET", "/set")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/get"), http.StatusOK, "")
}

func TestResponseHelpers(t *testing.T) {
	r := New()
	r.GET("/str", func(c *Context) { _ = c.String(http.StatusCreated, "1-a") })
	// Without values the format is written verbatim. A method value is used
	// so vet's printf check doesn't flag the intentional bare '%'.
	r.GET("/raw", func(c *Context) { str := c.String; _ = str(http.StatusOK, "100%") })
	r.GET("/json", func(c *Context) { _ = c.JSON(http.StatusOK, map[string]int{"a": 1}) })
	r.GET("/data", func(c *Context) { _ = c.Data(http.StatusOK, "application/octet-stream", []byte{1, 2}) })
	r.GET("/hdr", func(c *Context) {
		c.Header("X-A", "1")
		c.Header("X-B", "2")
		c.Header("X-B", "")
		c.Status(http.StatusNoContent)
	})

	rec := testutil.Serve(t, r, "GET", "/str")
	testutil.AssertResponse(t, rec, http.StatusCreated, "1-a")
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/raw"), http.StatusOK, "100%")

	rec = testutil.Serve(t, r, "GET", "/json")
	testutil.AssertResponse(t, rec, http.StatusOK, `{"a":1}`)
	if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
	}

	rec = testutil.Serve(t, r, "GET", "/data")
	testutil.AssertResponse(t, rec, http.StatusOK, "\x01\x02")

	rec = testutil.Serve(t, r, "GET", "/hdr")
	testutil.AssertResponse(t, rec, http.StatusNoContent, "")
	if rec.Header().Get("X-A") != "1" || rec.Header().Get("X-B") != "" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestJSONEncodingFailure(t *testing.T) {
	r := New()
	var err error
	r.GET("/bad", func(c *Context) { err = c.JSON(http.StatusOK, make(chan int)) })

	rec := testutil.Serve(t, r, "GET", "/bad")
	testutil.AssertResponse(t, rec, http.StatusInternalServerError, "")
	if err == nil {
		t.Error("expected encoding error")
	}
	if rec.Header().Get("Content-Type") == "application/json; charset=utf-8" {
		t.Error("JSON content type set on failed encoding")
	}
}

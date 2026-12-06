package minimux

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestReadBodyJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}
	newJSONContext := func(body string) *Context {
		return newContext(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(body)), nil, "", false, 1)
	}

	t.Run("decodes into struct", func(t *testing.T) {
		got, err := ReadBodyJSON[payload](newJSONContext(`{"name":"ada","age":36}`))
		if err != nil {
			t.Fatalf("ReadBodyJSON error: %v", err)
		}
		if got.Name != "ada" || got.Age != 36 {
			t.Errorf("payload = %+v", got)
		}
	})

	t.Run("invalid json returns error", func(t *testing.T) {
		_, err := ReadBodyJSON[payload](newJSONContext(`{"name":`))
		if err == nil {
			t.Fatal("expected error for invalid JSON")
		}
		if !strings.Contains(err.Error(), "minimux: decoding JSON request body") {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("empty body returns error", func(t *testing.T) {
		c := newContext(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), nil, "", false, 1)
		if _, err := ReadBodyJSON[payload](c); err == nil {
			t.Error("expected error for empty body")
		}
	})
}

func TestDefaultQuery(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		key      string
		fallback string
		want     string
	}{
		{"present value", "/?q=x", "q", "def", "x"},
		{"absent key", "/", "q", "def", "def"},
		{"first value wins", "/?q=a&q=b", "q", "def", "a"},
		{"empty fallback", "/", "q", "", ""},
		// A parameter that is present but empty (?q=) currently falls back.
		// Gin would return the empty value here because the key exists.
		{"present but empty falls back", "/?q=", "q", "def", "def"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newContext(httptest.NewRecorder(), httptest.NewRequest("GET", tc.target, nil), nil, "", false, 1)
			if got := c.DefaultQuery(tc.key, tc.fallback); got != tc.want {
				t.Errorf("DefaultQuery(%q, %q) = %q, want %q", tc.key, tc.fallback, got, tc.want)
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

func TestCookie(t *testing.T) {
	newCookieReqContext := func(cookie string) *Context {
		req := httptest.NewRequest("GET", "/", nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		return newContext(httptest.NewRecorder(), req, nil, "", false, 1)
	}

	t.Run("returns value", func(t *testing.T) {
		got, err := newCookieReqContext("session=abc123").Cookie("session")
		if err != nil {
			t.Fatalf("Cookie error: %v", err)
		}
		if got != "abc123" {
			t.Errorf("value = %q, want %q", got, "abc123")
		}
	})

	t.Run("url-unescapes value", func(t *testing.T) {
		got, err := newCookieReqContext("name=a%20b").Cookie("name")
		if err != nil {
			t.Fatalf("Cookie error: %v", err)
		}
		if got != "a b" {
			t.Errorf("value = %q, want %q", got, "a b")
		}
	})

	t.Run("missing cookie returns ErrNoCookie", func(t *testing.T) {
		_, err := newCookieReqContext("").Cookie("session")
		if !errors.Is(err, http.ErrNoCookie) {
			t.Errorf("err = %v, want http.ErrNoCookie", err)
		}
	})
}

func TestSetCookie(t *testing.T) {
	newCookieContext := func() (*httptest.ResponseRecorder, *Context) {
		rec := httptest.NewRecorder()
		return rec, newContext(rec, httptest.NewRequest("GET", "/", nil), nil, "", false, 1)
	}

	t.Run("all attributes", func(t *testing.T) {
		rec, c := newCookieContext()
		c.SetCookie(http.Cookie{
			Name:     "session",
			Value:    "abc123",
			MaxAge:   3600,
			Path:     "/app",
			Domain:   "example.com",
			SameSite: http.SameSiteStrictMode,
			Secure:   true,
			HttpOnly: true,
		})

		cookies := (&http.Response{Header: rec.Header()}).Cookies()
		if len(cookies) != 1 {
			t.Fatalf("got %d cookies, want 1 (Set-Cookie %q)", len(cookies), rec.Header().Get("Set-Cookie"))
		}
		got := cookies[0]
		if got.Name != "session" || got.Value != "abc123" || got.Path != "/app" ||
			got.Domain != "example.com" || got.MaxAge != 3600 ||
			got.SameSite != http.SameSiteStrictMode || !got.Secure || !got.HttpOnly {
			t.Errorf("cookie = %+v", got)
		}
	})

	t.Run("empty path defaults to root and max-age zero is a session", func(t *testing.T) {
		rec, c := newCookieContext()
		c.SetCookie(http.Cookie{Name: "a", Value: "b", SameSite: http.SameSiteLaxMode, HttpOnly: true, Secure: true})

		got := (&http.Response{Header: rec.Header()}).Cookies()[0]
		if got.Path != "/" {
			t.Errorf("Path = %q, want %q", got.Path, "/")
		}
		if got.MaxAge != 0 {
			t.Errorf("MaxAge = %d, want 0 (session cookie)", got.MaxAge)
		}
		if got.SameSite != http.SameSiteLaxMode {
			t.Errorf("SameSite = %v, want Lax", got.SameSite)
		}
	})

	t.Run("same-site none", func(t *testing.T) {
		rec, c := newCookieContext()
		c.SetCookie(http.Cookie{ //nolint:gosec // SameSite=None is intentionally exercised here
			Name:     "a",
			Value:    "b",
			Path:     "/",
			SameSite: http.SameSiteNoneMode,
			Secure:   true,
			HttpOnly: true,
		})

		got := (&http.Response{Header: rec.Header()}).Cookies()[0]
		if got.SameSite != http.SameSiteNoneMode {
			t.Errorf("SameSite = %v, want None", got.SameSite)
		}
	})

	t.Run("negative max-age deletes", func(t *testing.T) {
		rec, c := newCookieContext()
		c.SetCookie(http.Cookie{
			Name:     "gone",
			MaxAge:   -1,
			Path:     "/",
			SameSite: http.SameSiteLaxMode,
			Secure:   true,
			HttpOnly: true,
		})

		if header := rec.Header().Get("Set-Cookie"); !strings.Contains(header, "Max-Age=0") {
			t.Errorf("Set-Cookie = %q, want to contain Max-Age=0", header)
		}
	})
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

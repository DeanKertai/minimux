package tests

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/internal/testutil"
)

func TestClientIPThroughRouter(t *testing.T) {
	handler := func(c *minimux.Context) { _ = c.String(http.StatusOK, c.ClientIP()) }

	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	// 1.2.3.4 is supplied by the client; the trusted proxy appends 203.0.113.9.
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.9")

	// By default the proxy header is ignored.
	r := minimux.New()
	r.GET("/ip", handler)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	testutil.AssertResponse(t, rec, http.StatusOK, "192.0.2.1")

	// With trust enabled, the address appended by the proxy is used, not the
	// client-supplied entry.
	tr := minimux.New().SetTrustProxy(true)
	tr.GET("/ip", handler)
	rec = httptest.NewRecorder()
	tr.ServeHTTP(rec, req)
	testutil.AssertResponse(t, rec, http.StatusOK, "203.0.113.9")

	// With two trusted hops (for example a CDN in front of a load balancer),
	// the nearest proxy's entry is skipped and the address the outer proxy
	// appended is used.
	req.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.9, 198.51.100.7")
	two := minimux.New().SetTrustProxy(true).SetTrustedProxyHops(2)
	two.GET("/ip", handler)
	rec = httptest.NewRecorder()
	two.ServeHTTP(rec, req)
	testutil.AssertResponse(t, rec, http.StatusOK, "203.0.113.9")
}

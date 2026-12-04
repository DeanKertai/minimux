package tests

import (
	"net/http"
	"testing"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/internal/testutil"
)

func TestSetCookieThroughRouter(t *testing.T) {
	r := minimux.New()
	r.GET("/login", func(c *minimux.Context) {
		c.SetCookie(http.Cookie{
			Name:     "session",
			Value:    "s3cret",
			MaxAge:   600,
			SameSite: http.SameSiteLaxMode,
			Secure:   true,
			HttpOnly: true,
		})
		_ = c.String(http.StatusOK, "ok")
	})

	rec := testutil.Serve(t, r, http.MethodGet, "/login")
	testutil.AssertResponse(t, rec, http.StatusOK, "ok")

	cookies := (&http.Response{Header: rec.Header()}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1 (Set-Cookie %q)", len(cookies), rec.Header().Get("Set-Cookie"))
	}
	got := cookies[0]
	if got.Name != "session" || got.Value != "s3cret" || got.Path != "/" ||
		got.MaxAge != 600 || got.SameSite != http.SameSiteLaxMode || !got.Secure || !got.HttpOnly {
		t.Errorf("cookie = %+v", got)
	}
}

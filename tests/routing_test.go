package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DeanKertai/minimux"
	"github.com/DeanKertai/minimux/internal/testutil"
)

func TestMethodHelpers(t *testing.T) {
	r := minimux.New()
	r.GET("/r", text("get"))
	r.POST("/r", text("post"))
	r.PUT("/r", text("put"))
	r.PATCH("/r", text("patch"))
	r.DELETE("/r", text("delete"))
	r.OPTIONS("/r", text("options"))
	r.Handle("PROPFIND", "/r", text("propfind"))

	for method, want := range map[string]string{
		http.MethodGet: "get", http.MethodPost: "post", http.MethodPut: "put",
		http.MethodPatch: "patch", http.MethodDelete: "delete",
		http.MethodOptions: "options", "PROPFIND": "propfind",
	} {
		testutil.AssertResponse(t, testutil.Serve(t, r, method, "/r"), http.StatusOK, want)
	}

	// GET also serves HEAD (net/http behaviour).
	testutil.AssertResponse(t, testutil.Serve(t, r, http.MethodHead, "/r"), http.StatusOK, "")
}

func TestExplicitHEADTakesPrecedence(t *testing.T) {
	r := minimux.New()
	r.GET("/r", text("get"))
	r.HEAD("/r", func(c *minimux.Context) { c.Header("X-Head", "1"); c.Status(http.StatusNoContent) })

	rec := testutil.Serve(t, r, http.MethodHead, "/r")
	testutil.AssertResponse(t, rec, http.StatusNoContent, "")
	if rec.Header().Get("X-Head") != "1" {
		t.Error("explicit HEAD handler was not used")
	}
}

func TestAny(t *testing.T) {
	r := minimux.New()
	r.Any("/any", text("any"))
	r.POST("/any", text("post"))

	testutil.AssertResponse(t, testutil.Serve(t, r, http.MethodGet, "/any"), http.StatusOK, "any")
	testutil.AssertResponse(t, testutil.Serve(t, r, http.MethodDelete, "/any"), http.StatusOK, "any")
	testutil.AssertResponse(t, testutil.Serve(t, r, http.MethodPost, "/any"), http.StatusOK, "post")
}

func TestParams(t *testing.T) {
	r := minimux.New()
	r.GET("/users/{id}/posts/{postID}", func(c *minimux.Context) {
		_ = c.String(http.StatusOK, fmt.Sprintf("%s,%s,%s", c.Param("id"), c.Param("postID"), c.Param("missing")))
	})
	r.GET("/go/{name}", func(c *minimux.Context) { _ = c.String(http.StatusOK, c.Param("name")) })
	r.GET("/static/{filepath...}", func(c *minimux.Context) { _ = c.String(http.StatusOK, c.Param("filepath")) })

	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/users/42/posts/7"), http.StatusOK, "42,7,")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/go/gopher"), http.StatusOK, "gopher")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/static/css/site.css"), http.StatusOK, "css/site.css")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/static/"), http.StatusOK, "")
	// Escaped slashes stay inside a single wildcard and are decoded.
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/go/a%2Fb"), http.StatusOK, "a/b")
}

func TestFullPathAndQuery(t *testing.T) {
	r := minimux.New()
	api := r.Group("/api")
	api.GET("/items/{id}", func(c *minimux.Context) {
		_ = c.String(http.StatusOK, fmt.Sprintf("%s|%s", c.FullPath(), c.Query("q")))
	})
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/api/items/1?q=x"), http.StatusOK, "/api/items/{id}|x")
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	r := minimux.New()
	r.GET("/only-get", text("ok"))
	r.POST("/only-get", text("ok"))

	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/missing"), http.StatusNotFound, "")

	rec := testutil.Serve(t, r, http.MethodDelete, "/only-get")
	testutil.AssertResponse(t, rec, http.StatusMethodNotAllowed, "")
	if got := rec.Header().Get("Allow"); got != "GET, HEAD, POST" {
		t.Errorf("Allow = %q", got)
	}
}

func TestTrailingSlashSemantics(t *testing.T) {
	r := minimux.New()
	r.GET("/", text("root"))
	r.GET("/dir/", text("dir"))
	r.GET("/file", text("file"))

	// As in net/http, "/" and "/dir/" match their subtree ("/" matches
	// everything not matched elsewhere).
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/"), http.StatusOK, "root")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/anything"), http.StatusOK, "root")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/dir/"), http.StatusOK, "dir")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/dir/x"), http.StatusOK, "dir")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/file"), http.StatusOK, "file")

	// /dir redirects to /dir/ (net/http behaviour; 307 since Go 1.27).
	rec := testutil.Serve(t, r, "GET", "/dir")
	testutil.AssertResponse(t, rec, http.StatusTemporaryRedirect, "")
	if loc := rec.Header().Get("Location"); loc != "/dir/" {
		t.Errorf("Location = %q", loc)
	}
	// "/file/" is not a registered subtree, so it falls through to "/".
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/file/"), http.StatusOK, "root")
}

func TestPathCleaningRedirect(t *testing.T) {
	r := minimux.New()
	r.GET("/public", text("public"))
	admin := r.Group("/admin", func(c *minimux.Context) { c.AbortWithStatus(http.StatusForbidden) })
	admin.GET("/secret", text("secret"))

	// Traversal attempts are redirected to the cleaned path, never served
	// directly, so they cannot bypass group middleware.
	for _, target := range []string{"/public/../admin/secret", "//admin/secret", "/admin/./secret"} {
		rec := testutil.Serve(t, r, "GET", target)
		if rec.Code != http.StatusTemporaryRedirect {
			t.Errorf("%s: status = %d, want 307", target, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/admin/secret" {
			t.Errorf("%s: Location = %q", target, loc)
		}
	}
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/admin/secret"), http.StatusForbidden, "")
}

func TestAsteriskRequest(t *testing.T) {
	r := minimux.New()
	r.Any("/", text("root"))
	req := httptest.NewRequest(http.MethodOptions, "/", nil)
	req.RequestURI = "*"
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestNestedGroups(t *testing.T) {
	r := minimux.New()
	v1 := r.Group("/api").Group("/v1")
	v1.GET("/ping", text("pong"))
	v1.GET("", text("v1 root"))
	if v1.BasePath() != "/api/v1" {
		t.Errorf("BasePath = %q", v1.BasePath())
	}
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/api/v1/ping"), http.StatusOK, "pong")
	testutil.AssertResponse(t, testutil.Serve(t, r, "GET", "/api/v1"), http.StatusOK, "v1 root")
}

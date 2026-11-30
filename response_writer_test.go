package minimux

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DeanKertai/minimux/internal/testutil"
)

func TestResponseWriterTracking(t *testing.T) {
	rec := httptest.NewRecorder()
	w := newResponseWriter(rec)

	if w.Status() != http.StatusOK || w.Written() || w.Size() != 0 {
		t.Fatal("unexpected initial state")
	}

	w.WriteHeader(http.StatusAccepted)
	w.WriteHeader(http.StatusTeapot) // ignored: no "superfluous" call through
	n, err := w.Write([]byte("hello"))
	if err != nil || n != 5 {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if w.Status() != http.StatusAccepted || w.Size() != 5 || !w.Written() {
		t.Errorf("status=%d size=%d written=%v", w.Status(), w.Size(), w.Written())
	}
	if rec.Code != http.StatusAccepted {
		t.Errorf("recorder code = %d", rec.Code)
	}
	if w.Unwrap() != rec {
		t.Error("Unwrap did not return the underlying writer")
	}
}

func TestResponseWriterInformationalStatus(t *testing.T) {
	// 1xx responses must not finalise the response. A real server is used
	// because httptest.ResponseRecorder records 1xx codes as final.
	var writtenAfter1xx bool
	r := New()
	r.GET("/hints", func(c *Context) {
		c.Header("Link", "</style.css>; rel=preload")
		c.Status(http.StatusEarlyHints)
		writtenAfter1xx = c.Writer.Written()
		_ = c.String(http.StatusOK, "done")
	})
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/hints")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if writtenAfter1xx {
		t.Error("1xx marked response as written")
	}
}

func TestResponseWriterImplicitStatus(t *testing.T) {
	w := newResponseWriter(httptest.NewRecorder())
	_, _ = w.Write([]byte("x"))
	if w.Status() != http.StatusOK || !w.Written() {
		t.Error("implicit 200 not recorded")
	}
}

func TestResponseWriterInvalidStatusPanicsUnwritten(t *testing.T) {
	// httptest.ResponseRecorder panics on invalid codes, like net/http.
	w := newResponseWriter(httptest.NewRecorder())
	testutil.ExpectPanic(t, "invalid WriteHeader code", func() { w.WriteHeader(9999) })
	if w.Written() {
		t.Error("response marked written after panicking WriteHeader")
	}
}

func TestResponseWriterFlush(t *testing.T) {
	rec := httptest.NewRecorder()
	w := newResponseWriter(rec)
	w.Flush()
	if !rec.Flushed || !w.Written() {
		t.Error("Flush not forwarded")
	}
}

// plainWriter supports neither Flush nor Hijack.
type plainWriter struct{ http.ResponseWriter }

func TestResponseWriterUnsupported(t *testing.T) {
	w := newResponseWriter(plainWriter{httptest.NewRecorder()})
	w.Flush() // must not panic
	if w.Written() {
		t.Error("failed Flush marked response written")
	}
	if _, _, err := w.Hijack(); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("Hijack err = %v", err)
	}
}

type hijackWriter struct {
	http.ResponseWriter
	conn net.Conn
}

func (h hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) { return h.conn, nil, nil }

func TestResponseWriterHijack(t *testing.T) {
	server, client := net.Pipe()
	defer func() { _ = server.Close() }()
	defer func() { _ = client.Close() }()

	w := newResponseWriter(hijackWriter{httptest.NewRecorder(), server})
	conn, _, err := w.Hijack()
	if err != nil || conn != server || !w.Written() {
		t.Errorf("Hijack = %v, %v, written=%v", conn, err, w.Written())
	}
}

func TestResponseControllerThroughContext(t *testing.T) {
	// Handlers can use http.ResponseController on c.Writer (via Unwrap).
	r := New()
	r.GET("/rc", func(c *Context) {
		rc := http.NewResponseController(c.Writer)
		if err := rc.Flush(); err != nil {
			t.Errorf("Flush via ResponseController: %v", err)
		}
	})
	rec := testutil.Serve(t, r, "GET", "/rc")
	if !rec.Flushed {
		t.Error("not flushed")
	}
}

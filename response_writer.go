package minimux

import (
	"bufio"
	"net"
	"net/http"
)

// ResponseWriter extends http.ResponseWriter with response state tracking
type ResponseWriter interface {
	http.ResponseWriter
	http.Flusher
	http.Hijacker

	// Status returns the response status code (200 if not yet written)
	Status() int
	// Size returns the number of body bytes written
	Size() int
	// Written reports whether the status line/headers have been sent
	Written() bool
	// Unwrap returns the underlying http.ResponseWriter
	Unwrap() http.ResponseWriter
}

// responseWriter is the default ResponseWriter, tracking status, size and state
type responseWriter struct {
	http.ResponseWriter
	status  int
	size    int
	written bool
}

var _ ResponseWriter = (*responseWriter)(nil)

// newResponseWriter wraps w, defaulting the status to 200
func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{ResponseWriter: w, status: http.StatusOK}
}

// WriteHeader sends the status code. Calls after the header was written are ignored
func (w *responseWriter) WriteHeader(code int) {
	if w.written {
		return
	}
	// 1XX informational codes (except 101) are passed through without
	// finalizing the response, matching net/http
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	w.ResponseWriter.WriteHeader(code)
	w.status = code
	w.written = true
}

// Write sends the body, implying a 200 status if none was written yet
func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.size += n
	return n, err
}

// Status returns the status code (200 if not yet written)
func (w *responseWriter) Status() int { return w.status }

// Size returns the number of body bytes written
func (w *responseWriter) Size() int { return w.size }

// Written reports whether the status line and headers were sent
func (w *responseWriter) Written() bool { return w.written }

// Unwrap returns the underlying http.ResponseWriter
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush sends buffered data to the client, if the underlying writer supports it
func (w *responseWriter) Flush() {
	if err := http.NewResponseController(w.ResponseWriter).Flush(); err == nil {
		// Flushing commits the headers (implicitly with 200)
		w.written = true
	}
}

// Hijack takes over the connection, if the underlying writer supports it.
// It returns an error wrapping http.ErrNotSupported otherwise
func (w *responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		w.written = true
	}
	return conn, rw, err
}

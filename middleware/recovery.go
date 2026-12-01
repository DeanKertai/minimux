// Package middleware provides optional, ready-made minimux middleware
package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/DeanKertai/minimux"
)

// Recovery returns middleware that recovers from panics in downstream
// handlers, logs them with slog.Default() and responds with a generic 500
func Recovery() minimux.HandlerFunc {
	return RecoveryWithLogger(nil)
}

// RecoveryWithLogger is like Recovery but logs to the given logger.
// A nil logger means slog.Default()
//
// Panic details are never sent to the client. If the response had already
// started when the panic occurred, a clean 500 is impossible, so the
// connection is aborted (via http.ErrAbortHandler) to make the failure
// visible to the client rather than sending a truncated "successful"
// response. http.ErrAbortHandler panics are always propagated.
func RecoveryWithLogger(logger *slog.Logger) minimux.HandlerFunc {
	return func(c *minimux.Context) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(rec)
			}

			l := logger
			if l == nil {
				l = slog.Default()
			}
			l.Error("minimux: panic recovered",
				"panic", rec,
				"method", c.Request.Method,
				"path", c.Request.URL.Path,
				"stack", string(debug.Stack()),
			)

			c.Abort()
			if c.Writer.Written() {
				panic(http.ErrAbortHandler)
			}
			http.Error(c.Writer, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}()
		c.Next()
	}
}

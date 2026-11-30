// Package tests holds minimux's black-box tests. They use only
// the public API with no visibility to internal functions
package tests

import (
	"net/http"

	"github.com/DeanKertai/minimux"
)

// text returns a handler that writes s with status 200.
func text(s string) minimux.HandlerFunc {
	return func(c *minimux.Context) { _ = c.String(http.StatusOK, s) }
}

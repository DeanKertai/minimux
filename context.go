package minimux

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Context carries the request, writer, handler chain and per-request key/value store.
// A new Context is allocated for every request and is never reused, so it is
// safe to keep a reference to it (for example in a goroutine) to read keys.
// The Writer, however, must not be used after the handler chain returns
type Context struct {
	Request *http.Request
	Writer  ResponseWriter

	handlers         []HandlerFunc
	index            int
	aborted          bool
	fullPath         string
	trustProxy       bool // whether X-Forwarded-For may be trusted when resolving client IP
	trustedProxyHops int  // how many trusted proxies sit in front of the server

	mu   sync.RWMutex
	keys map[string]any
}

// newContext allocates a Context for a single request
func newContext(w http.ResponseWriter, r *http.Request, handlers []HandlerFunc, fullPath string, trustProxy bool, trustedProxyHops int) *Context {
	return &Context{
		Request:          r,
		Writer:           newResponseWriter(w),
		handlers:         handlers,
		index:            -1,
		aborted:          false,
		fullPath:         fullPath,
		trustProxy:       trustProxy,
		trustedProxyHops: trustedProxyHops,
	}
}

/* ---------- Flow control ---------- */

// Next runs the remaining handlers in the chain. Code after Next runs
// once the downstream handlers have returned
func (c *Context) Next() {
	c.index++
	for !c.aborted && c.index < len(c.handlers) {
		c.handlers[c.index](c)
		c.index++
	}
}

// Abort prevents remaining handlers from being called. It does not stop the
// current handler and does not write a response
func (c *Context) Abort() {
	c.aborted = true
}

// IsAborted reports whether Abort was called
func (c *Context) IsAborted() bool {
	return c.aborted
}

// AbortWithStatus aborts the chain and writes the status code
func (c *Context) AbortWithStatus(code int) {
	c.Abort()
	c.Writer.WriteHeader(code)
}

// AbortWithStatusJSON aborts the chain and writes obj as JSON
func (c *Context) AbortWithStatusJSON(code int, obj any) error {
	c.Abort()
	return c.JSON(code, obj)
}

/* ---------- Request helpers ---------- */

// Param returns the value of a path wildcard, e.g. "id" for "/users/{id}".
// It returns "" if the wildcard does not exist
func (c *Context) Param(name string) string {
	return c.Request.PathValue(name)
}

// Query returns the first value of the URL query parameter, or ""
func (c *Context) Query(key string) string {
	return c.Request.URL.Query().Get(key)
}

// DefaultQuery returns the first value of the URL query parameter, or the provided fallback
func (c *Context) DefaultQuery(key, fallback string) string {
	if v := c.Query(key); v != "" {
		return v
	}
	return fallback
}

// FullPath returns the registered route path (e.g. "/users/{id}"), or "" if
// the request did not match a route
func (c *Context) FullPath() string {
	return c.fullPath
}

// ReadBodyJSON decodes the request body, which is assumed to be JSON, into a
// value of type T and returns it. It returns an error if decoding fails
func ReadBodyJSON[T any](c *Context) (T, error) {
	var v T
	if err := json.NewDecoder(c.Request.Body).Decode(&v); err != nil {
		return v, fmt.Errorf("minimux: decoding JSON request body: %w", err)
	}
	return v, nil
}

// GetHeader returns the value of the request header for the given key.
// Convenience function for c.Request.Header.Get(key)
func (c *Context) GetHeader(key string) string {
	return c.Request.Header.Get(key)
}

// Cookie returns the value of the named request cookie. It returns
// http.ErrNoCookie if the cookie is not present. The value is URL-unescaped.
func (c *Context) Cookie(name string) (string, error) {
	cookie, err := c.Request.Cookie(name)
	if err != nil {
		return "", err
	}
	value, err := url.QueryUnescape(cookie.Value)
	if err != nil {
		return "", fmt.Errorf("minimux: decoding cookie %q: %w", name, err)
	}
	return value, nil
}

// ClientIP returns the client's IP address.
//
// By default the IP is taken from the connection's RemoteAddr. When the Engine
// was configured with SetTrustProxy(true), the address a trusted proxy appended
// to the X-Forwarded-For header is returned instead. Returns "" when no IP can be
// determined.
//
// Each proxy appends the address of the peer it received the connection from,
// so the client is the trustedProxyHops-th entry counting from the right of
// X-Forwarded-For. With the default of one hop (SetTrustedProxyHops) the
// right-most entry is used.
func (c *Context) ClientIP() string {
	if c.trustProxy {
		if xff := c.Request.Header.Get("X-Forwarded-For"); xff != "" {
			if ip := parseForwardedIP(xff, c.trustedProxyHops); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return host
}

// parseForwardedIP extracts the client IP from an X-Forwarded-For header value,
// skipping the hops trusted proxies appended. It returns nil when the header has
// fewer than hops entries or the client entry is not a valid IP.
func parseForwardedIP(xff string, hops int) net.IP {
	entries := strings.Split(xff, ",")
	idx := len(entries) - hops
	if idx < 0 {
		return nil
	}
	return net.ParseIP(strings.TrimSpace(entries[idx]))
}

/* ---------- Response helpers ---------- */

// Header sets a response header. An empty value deletes the header
func (c *Context) Header(key, value string) {
	if value == "" {
		c.Writer.Header().Del(key)
		return
	}
	c.Writer.Header().Set(key, value)
}

// SetCookie adds a Set-Cookie header to the response
func (c *Context) SetCookie(cookie http.Cookie) { //nolint:gosec // setter for a caller-provided cookie; not a cookie factory
	if cookie.Path == "" {
		cookie.Path = "/"
	}
	http.SetCookie(c.Writer, &cookie)
}

// Status writes the response status code
func (c *Context) Status(code int) {
	c.Writer.WriteHeader(code)
}

// String writes a text/plain response
func (c *Context) String(code int, value string) error {
	c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.Writer.WriteHeader(code)
	var err error
	_, err = io.WriteString(c.Writer, value)
	return err
}

// JSON encodes obj as JSON and writes it. Encoding happens before anything
// is written, so if it fails a 500 is sent instead and the error returned.
func (c *Context) JSON(code int, obj any) error {
	body, err := json.Marshal(obj)
	if err != nil {
		if !c.Writer.Written() {
			http.Error(c.Writer, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return fmt.Errorf("minimux: encoding JSON response: %w", err)
	}
	return c.Data(code, "application/json; charset=utf-8", body)
}

// Data writes raw bytes with the given content type.
func (c *Context) Data(code int, contentType string, data []byte) error {
	c.Writer.Header().Set("Content-Type", contentType)
	c.Writer.WriteHeader(code)
	_, err := c.Writer.Write(data)
	return err
}

/* -------- Per-request key store ------- */

// Set stores a value for the lifetime of the request
func (c *Context) Set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.keys == nil {
		c.keys = make(map[string]any)
	}
	c.keys[key] = value
}

// Get returns the value for key and whether it exists
func (c *Context) Get(key string) (value any, exists bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	value, exists = c.keys[key]
	return value, exists
}

// Delete removes key from the store
func (c *Context) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.keys, key)
}

// GetAs returns the value for key if it exists and has type T
func GetAs[T any](c *Context, key string) (value T, ok bool) {
	raw, exists := c.Get(key)
	if !exists {
		return value, false
	}
	value, ok = raw.(T)
	return value, ok
}

// SetString stores a string under key
func (c *Context) SetString(key, value string) { c.Set(key, value) }

// SetInt stores an int under key
func (c *Context) SetInt(key string, value int) { c.Set(key, value) }

// SetFloat64 stores a float64 under key
func (c *Context) SetFloat64(key string, value float64) { c.Set(key, value) }

// SetBool stores a bool under key
func (c *Context) SetBool(key string, value bool) { c.Set(key, value) }

// GetString returns the string stored under key, or ""
func (c *Context) GetString(key string) string {
	v, _ := GetAs[string](c, key)
	return v
}

// GetInt returns the int stored under key, or 0
func (c *Context) GetInt(key string) int {
	v, _ := GetAs[int](c, key)
	return v
}

// GetFloat64 returns the float64 stored under key, or 0
func (c *Context) GetFloat64(key string) float64 {
	v, _ := GetAs[float64](c, key)
	return v
}

// GetBool returns the bool stored under key, or false
func (c *Context) GetBool(key string) bool {
	v, _ := GetAs[bool](c, key)
	return v
}

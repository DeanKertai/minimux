package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/DeanKertai/minimux"
)

const (
	headerOrigin                        = "Origin"
	headerAccessControlRequestMethod    = "Access-Control-Request-Method"
	headerAccessControlRequestHeaders   = "Access-Control-Request-Headers"
	headerAccessControlAllowOrigin      = "Access-Control-Allow-Origin"
	headerAccessControlAllowMethods     = "Access-Control-Allow-Methods"
	headerAccessControlAllowHeaders     = "Access-Control-Allow-Headers"
	headerAccessControlAllowCredentials = "Access-Control-Allow-Credentials"
	headerAccessControlExposeHeaders    = "Access-Control-Expose-Headers"
	headerAccessControlMaxAge           = "Access-Control-Max-Age"
	headerVary                          = "Vary"
)

// defaultSchemas are the URL schemes accepted in CorsConfig.AllowOrigins
var defaultSchemas = []string{"http://", "https://"}

// CorsConfig configures the Cors middleware. At least one of AllowAllOrigins,
// AllowOrigins or AllowOriginFunc must allow the request's origin, otherwise
// cross-origin requests are rejected with 403
type CorsConfig struct {
	// AllowAllOrigins allows every origin. It cannot be combined with
	// AllowOrigins or AllowOriginFunc
	AllowAllOrigins bool

	// AllowOrigins lists the origins allowed to make cross-origin requests,
	// for example "https://example.com". A value of "*" allows all origins
	AllowOrigins []string

	// AllowOriginFunc reports whether the given origin is allowed. It is
	// consulted in addition to AllowOrigins
	AllowOriginFunc func(origin string) bool

	// AllowMethods lists the methods allowed in cross-origin requests, for
	// example "GET" or "POST"
	AllowMethods []string

	// AllowHeaders lists the request headers allowed in cross-origin requests,
	// for example "Content-Type"
	AllowHeaders []string

	// AllowCredentials allows requests to include credentials such as cookies
	// or HTTP authentication
	AllowCredentials bool

	// ExposeHeaders lists the response headers exposed to the browser
	ExposeHeaders []string

	// MaxAge is how long a preflight response may be cached by the browser
	MaxAge time.Duration
}

// cors is the validated, precomputed form of a CorsConfig
type cors struct {
	allowAllOrigins  bool
	allowOrigins     []string
	allowOriginFunc  func(origin string) bool
	normalHeaders    http.Header
	preflightHeaders http.Header
}

// Cors returns middleware that implements Cross-Origin Resource Sharing (CORS)
// as configured by config.
//
// It sets the relevant Access-Control-* response headers, answers preflight
// (OPTIONS) requests with 204, and rejects requests from origins that are not
// allowed with 403. Requests without an Origin header and same-origin requests
// pass through with no Access-Control-* headers.
//
// Every response gets "Vary: Origin", so a shared cache never serves a
// response made for one origin to another.
//
// A request is same-origin only when its Origin matches the scheme of the
// connection (https when the request arrived over TLS, http otherwise) and
// the Host header. Behind a proxy that terminates TLS or rewrites Host the
// site's own origin is not detected, so list it in AllowOrigins.
//
// Cors panics if config is invalid (for example when no origin is allowed,
// when AllowAllOrigins is combined with AllowOrigins/AllowOriginFunc, or when
// AllowCredentials is combined with a wildcard origin).
func Cors(config CorsConfig) minimux.HandlerFunc {
	c := newCors(config)
	return func(ctx *minimux.Context) {
		c.apply(ctx)
	}
}

// newCors validates config and precomputes the response headers.
func newCors(config CorsConfig) *cors {
	if err := config.validate(); err != nil {
		panic("cors middleware: " + err.Error())
	}

	allowAllOrigins := config.allowsAllOrigins()

	return &cors{
		allowAllOrigins:  allowAllOrigins,
		allowOrigins:     normalize(config.AllowOrigins),
		allowOriginFunc:  config.AllowOriginFunc,
		normalHeaders:    generateNormalHeaders(config, allowAllOrigins),
		preflightHeaders: generatePreflightHeaders(config, allowAllOrigins),
	}
}

// apply implements the middleware for a single request
func (c *cors) apply(ctx *minimux.Context) {
	// Every response depends on Origin, including pass-through and 403
	// responses, so shared caches must key on it
	ctx.Writer.Header().Add(headerVary, headerOrigin)

	origin := ctx.GetHeader(headerOrigin)
	if origin == "" {
		// Not a CORS request.
		ctx.Next()
		return
	}

	if sameOrigin(ctx.Request, origin) {
		// Same-origin request that happens to carry an Origin header
		ctx.Next()
		return
	}

	if !c.originAllowed(origin) {
		ctx.AbortWithStatus(http.StatusForbidden)
		return
	}

	if ctx.Request.Method == http.MethodOptions {
		c.applyHeaders(ctx, c.preflightHeaders)
		if !c.allowAllOrigins {
			ctx.Header(headerAccessControlAllowOrigin, origin)
		}
		ctx.AbortWithStatus(http.StatusNoContent)
		return
	}

	c.applyHeaders(ctx, c.normalHeaders)
	if !c.allowAllOrigins {
		ctx.Header(headerAccessControlAllowOrigin, origin)
	}
	ctx.Next()
}

// sameOrigin reports whether origin matches the scheme and host the request
// arrived on. The scheme is taken from the connection, never from a header,
// so an http origin is not same-origin with an https request or the reverse
func sameOrigin(r *http.Request, origin string) bool {
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	return origin == scheme+r.Host
}

// originAllowed reports whether origin may make a cross-origin request
func (c *cors) originAllowed(origin string) bool {
	if c.allowAllOrigins {
		return true
	}
	for _, allowed := range c.allowOrigins {
		if allowed == origin {
			return true
		}
	}
	if c.allowOriginFunc != nil {
		return c.allowOriginFunc(origin)
	}
	return false
}

// applyHeaders copies the precomputed headers onto the response
func (c *cors) applyHeaders(ctx *minimux.Context, headers http.Header) {
	dst := ctx.Writer.Header()
	for key, values := range headers {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

// validate reports whether config is usable. The returned error does not carry
// the middleware's package prefix
func (c CorsConfig) validate() error {
	hasOriginFunc := c.AllowOriginFunc != nil

	if c.AllowAllOrigins && (hasOriginFunc || len(c.AllowOrigins) > 0) {
		return errors.New("CorsConfig: AllowAllOrigins conflicts with AllowOrigins or AllowOriginFunc")
	}
	if !c.AllowAllOrigins && !hasOriginFunc && len(c.AllowOrigins) == 0 {
		return errors.New("CorsConfig: at least one of AllowAllOrigins, AllowOrigins or AllowOriginFunc is required")
	}
	// Browsers reject a wildcard origin combined with credentials, so the
	// response would silently break for every cross-origin caller
	if c.AllowCredentials && c.allowsAllOrigins() {
		return errors.New("CorsConfig: AllowCredentials cannot be combined with a wildcard origin (AllowAllOrigins or \"*\")")
	}
	for _, origin := range c.AllowOrigins {
		if strings.Contains(origin, "*") || hasAllowedSchema(origin) {
			continue
		}
		return fmt.Errorf("CorsConfig: origin %q must contain '*' or begin with %s",
			origin, strings.Join(defaultSchemas, " or "))
	}
	return nil
}

// allowsAllOrigins reports whether config allows every origin, either through
// the AllowAllOrigins field or a "*" entry in AllowOrigins
func (c CorsConfig) allowsAllOrigins() bool {
	if c.AllowAllOrigins {
		return true
	}
	for _, origin := range c.AllowOrigins {
		if origin == "*" {
			return true
		}
	}
	return false
}

// hasAllowedSchema reports whether origin begins with an allowed URL scheme
func hasAllowedSchema(origin string) bool {
	origin = strings.ToLower(origin)
	for _, schema := range defaultSchemas {
		if strings.HasPrefix(origin, schema) {
			return true
		}
	}
	return false
}

// generateNormalHeaders builds the headers sent with a non-preflight response
func generateNormalHeaders(c CorsConfig, allowAllOrigins bool) http.Header {
	headers := make(http.Header)
	if c.AllowCredentials {
		headers.Set(headerAccessControlAllowCredentials, "true")
	}
	if len(c.ExposeHeaders) > 0 {
		headers.Set(headerAccessControlExposeHeaders, strings.Join(mapStrings(normalize(c.ExposeHeaders), http.CanonicalHeaderKey), ","))
	}
	if allowAllOrigins {
		headers.Set(headerAccessControlAllowOrigin, "*")
	}
	return headers
}

// generatePreflightHeaders builds the headers sent with a preflight response
func generatePreflightHeaders(c CorsConfig, allowAllOrigins bool) http.Header {
	headers := make(http.Header)
	if c.AllowCredentials {
		headers.Set(headerAccessControlAllowCredentials, "true")
	}
	if len(c.AllowMethods) > 0 {
		headers.Set(headerAccessControlAllowMethods, strings.Join(mapStrings(normalize(c.AllowMethods), strings.ToUpper), ","))
	}
	if len(c.AllowHeaders) > 0 {
		headers.Set(headerAccessControlAllowHeaders, strings.Join(mapStrings(normalize(c.AllowHeaders), http.CanonicalHeaderKey), ","))
	}
	if c.MaxAge > 0 {
		headers.Set(headerAccessControlMaxAge, strconv.FormatInt(int64(c.MaxAge/time.Second), 10))
	}
	if allowAllOrigins {
		headers.Set(headerAccessControlAllowOrigin, "*")
	} else {
		// Caches must also key on these for non-wildcard origins. Vary: Origin
		// is added by apply.
		headers.Add(headerVary, headerAccessControlRequestMethod)
		headers.Add(headerVary, headerAccessControlRequestHeaders)
	}
	return headers
}

// normalize trims, lower-cases and de-duplicates values, preserving order
func normalize(values []string) []string {
	if values == nil {
		return nil
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

// mapStrings maps fn over values into a new slice
func mapStrings(values []string, fn func(string) string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = fn(value)
	}
	return out
}

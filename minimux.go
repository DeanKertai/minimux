package minimux

import (
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/DeanKertai/minimux/internal/pattern"
)

// HandlerFunc is the signature shared by route handlers and middleware
type HandlerFunc func(*Context)

// Engine is the root router
type Engine struct {
	RouterGroup

	mux              *http.ServeMux
	trustProxy       atomic.Bool
	trustedProxyHops atomic.Int64
	mu               sync.RWMutex
}

// SetTrustProxy controls whether Context.ClientIP trusts the X-Forwarded-For
// header. It is disabled by default
//
// Enable it only when running behind a trusted reverse proxy that sets
// the header, because clients can spoof it otherwise
func (e *Engine) SetTrustProxy(trust bool) *Engine {
	e.trustProxy.Store(trust)

	// Return Engine so it can be chained
	return e
}

// SetTrustedProxyHops sets how many trusted proxies sit in front of minimux,
// used by Context.ClientIP when SetTrustProxy is enabled. It defaults to 1.
//
// Each proxy appends the address of the peer it received the connection from,
// so the client is the nth entry counting from the right of X-Forwarded-For.
// It returns the Engine for chaining. It panics if n is less than 1.
func (e *Engine) SetTrustedProxyHops(n int) *Engine {
	if n < 1 {
		panic(fmt.Sprintf("minimux: SetTrustedProxyHops requires n >= 1, got %d", n))
	}
	e.trustedProxyHops.Store(int64(n))
	return e
}

// New returns an Engine with no routes or middleware registered
func New() *Engine {
	e := &Engine{mux: http.NewServeMux()}
	e.trustedProxyHops.Store(1)
	e.RouterGroup = RouterGroup{engine: e, prefix: "/"}
	return e
}

// route is the http.Handler registered on the underlying ServeMux for each route
type route struct {
	engine   *Engine
	handlers []HandlerFunc
	fullPath string
}

// ServeHTTP runs the route's handler chain
func (rt *route) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	newContext(
		w, r, rt.handlers, rt.fullPath,
		rt.engine.trustProxy.Load(), int(rt.engine.trustedProxyHops.Load())).Next()
}

// ServeHTTP runs the matched route, or the global middleware around the
// fallback handler when no route matches
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var fallback http.Handler = e.mux
	if r.RequestURI != "*" {
		h, _ := e.mux.Handler(r)
		if _, ok := h.(*route); ok {
			e.mux.ServeHTTP(w, r)
			return
		}
		fallback = h
	}

	e.mu.RLock()
	global := e.handlers // the root group's middleware is the global middleware
	e.mu.RUnlock()

	final := func(c *Context) { fallback.ServeHTTP(c.Writer, c.Request) }
	chain := make([]HandlerFunc, 0, len(global)+1)
	chain = append(chain, global...)
	chain = append(chain, final)
	newContext(w, r, chain, "", e.trustProxy.Load(), int(e.trustedProxyHops.Load())).Next()
}

/* -------- Route Grouping -------- */

// RouterGroup registers routes that share a path prefix and middleware stack
type RouterGroup struct {
	engine    *Engine
	parent    *RouterGroup
	prefix    string
	handlers  []HandlerFunc
	hasRoutes bool
}

// BasePath returns the absolute path prefix of the group
func (g *RouterGroup) BasePath() string {
	return g.prefix
}

// Use appends middleware to the group. Middleware added to the Engine runs
// for every request, including unmatched ones
//
// Panics if routes were already registered on this group or any of its
// sub-groups, because those routes would otherwise silently miss the middleware
func (g *RouterGroup) Use(middleware ...HandlerFunc) *RouterGroup {
	validateHandlers("Use", middleware)

	g.engine.mu.Lock()
	defer g.engine.mu.Unlock()

	if g.hasRoutes {
		panic(fmt.Sprintf("minimux: Use called on group %q after routes were registered on it or its sub-groups; "+
			"register middleware before routes", g.prefix))
	}
	g.handlers = append(g.handlers, middleware...)
	return g
}

// Group creates a sub-group with the given path prefix (relative to this group)
func (g *RouterGroup) Group(relativePath string, middleware ...HandlerFunc) *RouterGroup {
	mustValidatePath(relativePath)
	validateHandlers("Group", middleware)

	return &RouterGroup{
		engine:   g.engine,
		parent:   g,
		prefix:   pattern.Join(g.prefix, relativePath),
		handlers: slices.Clone(middleware),
	}
}

// Handle registers handlers for the given HTTP method and path (relative to the group)
func (g *RouterGroup) Handle(method, relativePath string, handlers ...HandlerFunc) *RouterGroup {
	if !pattern.ValidMethod(method) {
		panic(fmt.Sprintf("minimux: invalid HTTP method %q", method))
	}
	return g.handle(method, relativePath, handlers)
}

/* -------- Method Registering -------- */

// GET registers a route for GET requests
func (g *RouterGroup) GET(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodGet, path, handlers)
}

// POST registers a route for POST requests
func (g *RouterGroup) POST(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodPost, path, handlers)
}

// PUT registers a route for PUT requests
func (g *RouterGroup) PUT(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodPut, path, handlers)
}

// PATCH registers a route for PATCH requests
func (g *RouterGroup) PATCH(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodPatch, path, handlers)
}

// DELETE registers a route for DELETE requests
func (g *RouterGroup) DELETE(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodDelete, path, handlers)
}

// HEAD registers a route for HEAD requests
func (g *RouterGroup) HEAD(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodHead, path, handlers)
}

// OPTIONS registers a route for OPTIONS requests
func (g *RouterGroup) OPTIONS(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle(http.MethodOptions, path, handlers)
}

// Any registers a route matching all HTTP methods. Method-specific
// routes on the same path take precedence
func (g *RouterGroup) Any(path string, handlers ...HandlerFunc) *RouterGroup {
	return g.handle("", path, handlers)
}

// handle registers a route. An empty method matches all methods.
func (g *RouterGroup) handle(method, relativePath string, handlers []HandlerFunc) *RouterGroup {
	mustValidatePath(relativePath)
	if len(handlers) == 0 {
		panic(fmt.Sprintf("minimux: no handlers provided for route %q", relativePath))
	}
	validateHandlers("route", handlers)

	fullPath := pattern.Join(g.prefix, relativePath)
	muxPattern := fullPath
	if method != "" {
		muxPattern = method + " " + muxPattern
	}

	g.engine.mu.Lock()
	defer g.engine.mu.Unlock()

	rt := &route{engine: g.engine, handlers: g.combineHandlers(handlers), fullPath: fullPath}
	g.engine.mux.Handle(muxPattern, rt)

	for p := g; p != nil; p = p.parent {
		p.hasRoutes = true
	}
	return g
}

// combineHandlers returns a new slice containing the middleware of every
// ancestor group (outermost first), this group's middleware, then handlers.
// The caller must hold engine.mu.
func (g *RouterGroup) combineHandlers(handlers []HandlerFunc) []HandlerFunc {
	var lineage []*RouterGroup
	for p := g; p != nil; p = p.parent {
		lineage = append(lineage, p)
	}

	var chain []HandlerFunc
	for _, l := range slices.Backward(lineage) {
		chain = append(chain, l.handlers...)
	}
	return append(chain, handlers...)
}

// mustValidatePath panics if p is not a valid route path
func mustValidatePath(p string) {
	if err := pattern.ValidatePath(p); err != nil {
		panic("minimux: " + err.Error())
	}
}

// validateHandlers panics if any handler is nil
func validateHandlers(where string, handlers []HandlerFunc) {
	for i, h := range handlers {
		if h == nil {
			panic(fmt.Sprintf("minimux: nil handler at position %d passed to %s", i, where))
		}
	}
}

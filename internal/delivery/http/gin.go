package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// newEngine returns a Gin engine that routes like the http.ServeMux it
// replaced: matching on escaped path segments and never redirecting. A
// known path with another method falls through to NoRoute, as it fell
// through to the "/api/" catch-all, instead of answering 405. Handlers stay
// plain http.Handlers reading r.PathValue.
func newEngine() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	engine := gin.New()
	engine.HandleMethodNotAllowed = false
	engine.RedirectTrailingSlash = false
	engine.RedirectFixedPath = false
	engine.UseEscapedPath = true
	engine.UnescapePathValues = true
	engine.Use(copyPathValues)

	// No handler asks Gin for the client IP; realIP works it out from
	// TrustedProxies. Trusting none keeps c.ClientIP from ever believing a
	// forwarded header.
	_ = engine.SetTrustedProxies(nil)

	return engine
}

// copyPathValues hands Gin's path parameters to the request, where handlers
// read them with r.PathValue.
func copyPathValues(c *gin.Context) {
	for _, p := range c.Params {
		c.Request.SetPathValue(p.Key, p.Value)
	}
}

// fromMiddleware turns stdlib middleware into a Gin handler. The chain goes
// on, with the request the middleware passed along, only if the middleware
// calls its next handler; otherwise it has answered and the chain stops.
func fromMiddleware(middleware func(http.Handler) http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		passed := false

		middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			passed = true
			c.Request = r
			c.Next()
		})).ServeHTTP(c.Writer, c.Request)

		if !passed {
			c.Abort()
		}
	}
}

// routeGroup registers http.HandlerFuncs on a Gin router. get also answers
// HEAD, as a "GET" ServeMux pattern did.
type routeGroup struct {
	gin.IRouter
}

func (g routeGroup) get(path string, h http.HandlerFunc) {
	g.GET(path, gin.WrapF(h))
	g.HEAD(path, gin.WrapF(h))
}

func (g routeGroup) post(path string, h http.HandlerFunc) {
	g.POST(path, gin.WrapF(h))
}

func (g routeGroup) put(path string, h http.HandlerFunc) {
	g.PUT(path, gin.WrapF(h))
}

func (g routeGroup) patch(path string, h http.HandlerFunc) {
	g.PATCH(path, gin.WrapF(h))
}

func (g routeGroup) delete(path string, h http.HandlerFunc) {
	g.DELETE(path, gin.WrapF(h))
}

// apiNotFoundOrSPA is the NoRoute fallback: unknown paths under /api/ get a
// JSON 404, everything else the single-page app.
func apiNotFoundOrSPA(spa http.Handler) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isAPIPath(c.Request.URL.Path) {
			writeError(c.Writer, http.StatusNotFound, "not found")
			return
		}

		// Gin presets 404 before running NoRoute; a file the SPA writes
		// without calling WriteHeader must still answer 200.
		c.Status(http.StatusOK)
		spa.ServeHTTP(c.Writer, c.Request)
	}
}

func isAPIPath(path string) bool {
	return len(path) >= len("/api/") && path[:len("/api/")] == "/api/"
}

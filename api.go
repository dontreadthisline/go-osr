package wayrouter

import (
	"net/http"

	"wayrouter/bootstrap"
)

// OpenAPI creates an independent HTTP handler. Concurrency and expansion
// limits apply across all profiles. Each request owns its search state.
func OpenAPI(dir string, concurrency, expansions int) (http.Handler, error) {
	return OpenAPIWithNavigation(dir, "", concurrency, expansions)
}

// OpenAPIWithNavigation adds OSM highway types and signs when navDir is set.
// The ordered junction alternatives are available even without the sidecar.
func OpenAPIWithNavigation(dir, navDir string, concurrency, expansions int) (http.Handler, error) {
	return bootstrap.Handler(dir, navDir, concurrency, expansions)
}

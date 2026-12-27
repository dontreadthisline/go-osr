// Package routes registers the exact paths, HTTP methods and CORS policy.
package routes

import (
	"net/http"

	"wayrouter/app/http/controllers"
	"wayrouter/app/services"
	"wayrouter/internal/routing"
)

type endpoint struct {
	method string
	handle http.HandlerFunc
}

// Web deliberately matches URL.Path literally. Redirecting a malformed POST
// to a cleaned path would change the previous JSON 404 contract.
func Web(s *services.Service) http.Handler {
	c := controllers.Controller{Service: s}
	paths := map[string]endpoint{
		"/api/health":    {http.MethodGet, c.Health},
		"/api/route":     {http.MethodPost, c.Route},
		"/api/graph":     {http.MethodPost, c.Layer(routing.Roads)},
		"/api/levels":    {http.MethodPost, c.Layer(routing.Levels)},
		"/api/platforms": {http.MethodPost, c.Layer(routing.Platforms)},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		ep, ok := paths[r.URL.Path]
		switch {
		case !ok:
			controllers.Problem(w, http.StatusNotFound, "Not Found")
		case r.Method == http.MethodOptions:
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type")
			h.Set("Access-Control-Max-Age", "3600")
			w.WriteHeader(http.StatusNoContent)
		case r.Method != ep.method:
			h.Set("Allow", ep.method)
			controllers.Problem(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		default:
			ep.handle(w, r)
		}
	})
}

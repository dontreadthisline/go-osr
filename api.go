package wayrouter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

type location struct {
	Lat   *float64 `json:"lat"`
	Lng   *float64 `json:"lng"`
	Level *float64 `json:"level"`
}

func (l location) point() Point { return Point{*l.Lng, *l.Lat} }
func (l location) valid() bool  { return l.Lat != nil && l.Lng != nil && l.point().valid() }
func (l location) level() float64 {
	if l.Level == nil {
		return 0
	}
	return level(levelCode(*l.Level))
}

type request struct {
	Start       location `json:"start"`
	Destination location `json:"destination"`
	Profile     string   `json:"profile"`
	Direction   string   `json:"direction"`
	Routing     string   `json:"routing"`
	Max         int      `json:"max"`
	FootSpeed   *float64 `json:"footSpeed"`
	Uturn       bool     `json:"uturn"`
}

type service struct {
	net   *network
	slots chan struct{}
	limit int
}

// OpenAPI creates an independent HTTP handler. Concurrency and expansion
// limits apply across all profiles. Each request owns its search state.
func OpenAPI(dir string, concurrency, expansions int) (http.Handler, error) {
	return OpenAPIWithNavigation(dir, "", concurrency, expansions)
}

// OpenAPIWithNavigation adds OSM highway types and signs when navDir is set.
// The ordered junction alternatives are available even without the sidecar.
func OpenAPIWithNavigation(dir, navDir string, concurrency, expansions int) (http.Handler, error) {
	if concurrency <= 0 || expansions <= 0 {
		return nil, errors.New("limits must be positive")
	}
	n, err := openNetwork(dir)
	if err != nil {
		return nil, err
	}
	if navDir != "" {
		if err := n.loadNavigation(navDir); err != nil {
			return nil, err
		}
	}
	return &service{n, make(chan struct{}, concurrency), expansions}, nil
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"detail": msg})
}
func invalid(w http.ResponseWriter, msg string) {
	respond(w, 422, map[string]any{"detail": []any{map[string]any{"loc": []string{"body"}, "msg": msg, "type": "value_error"}}})
}
func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	path := r.URL.Path
	allowed := "POST"
	switch path {
	case "/api/health":
		allowed = "GET"
	case "/api/route", "/api/graph", "/api/levels", "/api/platforms":
	default:
		problem(w, 404, "Not Found")
		return
	}
	if r.Method == "OPTIONS" {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Max-Age", "3600")
		w.WriteHeader(204)
		return
	}
	if r.Method != allowed {
		w.Header().Set("Allow", allowed)
		problem(w, 405, "Method Not Allowed")
		return
	}
	if allowed == "GET" {
		g := s.net.modes["car"]
		respond(w, 200, map[string]any{"status": "ok", "n_ways": len(g.way), "n_nodes": len(g.node)})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			problem(w, 413, "request too large")
		} else {
			invalid(w, "invalid body")
		}
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		invalid(w, "expected JSON object")
		return
	}
	for key, v := range fields {
		if string(v) == "null" && (key == "profile" || path == "/api/route" && (key == "direction" || key == "routing" || key == "uturn" || key == "max")) {
			invalid(w, key+" cannot be null")
			return
		}
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		problem(w, 503, "service busy")
		return
	}
	if path != "/api/route" {
		s.net.bbox(w, path, body)
		return
	}
	req := request{Profile: "foot", Direction: "forward", Routing: "dijkstra", Max: 3600, Uturn: true}
	if json.Unmarshal(body, &req) != nil || !req.Start.valid() || !req.Destination.valid() || req.Max < 1 || req.Max > 100000 || req.FootSpeed != nil && (*req.FootSpeed <= 0 || *req.FootSpeed > 10) {
		invalid(w, "invalid route coordinates, types, max or footSpeed")
		return
	}
	if req.Routing != "dijkstra" {
		problem(w, 400, "routing algorithm not supported: "+req.Routing)
		return
	}
	g := s.net.modes[req.Profile]
	if g == nil {
		problem(w, 400, "unknown profile: "+req.Profile)
		return
	}
	switch req.Direction {
	case "forward":
	case "backward":
		req.Start, req.Destination = req.Destination, req.Start
	default:
		problem(w, 400, "unknown direction: "+req.Direction)
		return
	}
	speed := 1.2
	if req.FootSpeed != nil {
		speed = *req.FootSpeed
	}
	if req.Profile == "wheelchair" && speed == 1.2 {
		speed = .8
	}
	t := routeSearch{s.net, g, req.Profile, speed, req.Uturn, req.Max, s.limit}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := t.route(ctx, req.Start, req.Destination)
	switch err {
	case nil:
		respond(w, 200, result)
	case ErrSnap, ErrUnreachable:
		problem(w, 404, "could not find a valid path")
	case ErrLimit:
		problem(w, 503, "expansion limit reached")
	case context.DeadlineExceeded, context.Canceled:
		problem(w, 504, "search canceled")
	default:
		problem(w, 500, "inconsistent route")
	}
}

// Package controllers translates HTTP requests to routing operations.
package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"

	"wayrouter/app/services"
	"wayrouter/internal/routing"
)

type Controller struct{ Service *services.Service }

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func Problem(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"detail": msg})
}

func invalid(w http.ResponseWriter, msg string) {
	respond(w, 422, map[string]any{"detail": []any{map[string]any{"loc": []string{"body"}, "msg": msg, "type": "value_error"}}})
}

func (c Controller) Health(w http.ResponseWriter, r *http.Request) {
	ways, nodes := c.Service.Size()
	respond(w, 200, map[string]any{"status": "ok", "n_ways": ways, "n_nodes": nodes})
}

// JSON null otherwise silently preserves a Go scalar's default value.
func readObject(w http.ResponseWriter, r *http.Request, required ...string) []byte {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			Problem(w, 413, "request too large")
		} else {
			invalid(w, "invalid body")
		}
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		invalid(w, "expected JSON object")
		return nil
	}

	for _, key := range required {
		if string(fields[key]) == "null" {
			invalid(w, key+" cannot be null")
			return nil
		}
	}
	return body
}

type location struct {
	Lat   *float64 `json:"lat"`
	Lng   *float64 `json:"lng"`
	Level *float64 `json:"level"`
}

func (l location) decode() (routing.Location, bool) {
	if l.Lat == nil || l.Lng == nil {
		return routing.Location{}, false
	}
	p := routing.Point{*l.Lng, *l.Lat}
	return routing.Location{Point: p, Level: l.Level}, routing.ValidPoint(p)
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

func (c Controller) Route(w http.ResponseWriter, r *http.Request) {
	body := readObject(w, r, "profile", "direction", "routing", "uturn", "max")
	if body == nil {
		return
	}
	release, ok := c.Service.Acquire()
	if !ok {
		Problem(w, 503, "service busy")
		return
	}
	defer release()
	req := request{Profile: "foot", Direction: "forward", Routing: "dijkstra", Max: 3600, Uturn: true}
	err := json.Unmarshal(body, &req)
	start, okStart := req.Start.decode()
	end, okEnd := req.Destination.decode()
	if err != nil || !okStart || !okEnd || req.Max < 1 || req.Max > 100000 || req.FootSpeed != nil && (*req.FootSpeed <= 0 || *req.FootSpeed > 10) {
		invalid(w, "invalid route coordinates, types, max or footSpeed")
		return
	}
	result, err := c.Service.Route(r.Context(), services.RouteRequest{
		Start: start, Destination: end, Profile: req.Profile, Direction: req.Direction, Routing: req.Routing, Max: req.Max, FootSpeed: req.FootSpeed, Uturn: req.Uturn,
	})
	var unsupported services.Unsupported
	switch {
	case err == nil:
		respond(w, 200, result)
	case errors.As(err, &unsupported):
		Problem(w, 400, err.Error())
	case err == routing.ErrSnap || err == routing.ErrUnreachable:
		Problem(w, 404, "could not find a valid path")
	case err == routing.ErrLimit:
		Problem(w, 503, "expansion limit reached")
	case err == context.DeadlineExceeded || err == context.Canceled:
		Problem(w, 504, "search canceled")
	default:
		Problem(w, 500, "inconsistent route")
	}
}

func (c Controller) Layer(layer routing.Layer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := readObject(w, r, "profile")
		if body == nil {
			return
		}
		release, ok := c.Service.Acquire()
		if !ok {
			Problem(w, 503, "service busy")
			return
		}
		defer release()
		var req struct {
			Waypoints []*float64 `json:"waypoints"`
			Level     *float64   `json:"level"`
			Profile   string     `json:"profile"`
		}
		if json.Unmarshal(body, &req) != nil || len(req.Waypoints) != 4 || slices.Contains(req.Waypoints, nil) {
			invalid(w, "expected four waypoints")
			return
		}
		p := req.Waypoints
		b := routing.Bounds{West: *p[0], South: *p[1], East: *p[2], North: *p[3]}
		if !b.Valid() {
			invalid(w, "invalid bounding box")
			return
		}
		result, err := c.Service.Query(layer, b, req.Level)
		if err != nil {
			Problem(w, 413, err.Error())
			return
		}
		respond(w, 200, result)
	}
}

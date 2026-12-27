// Package wayrouter provides distance routing and HTTP handlers for py-osr extracts.
package wayrouter

import "wayrouter/internal/routing"

// Point is a WGS84 longitude and latitude in degrees.
type Point = routing.Point

// Turn forbids a directed change of way at an extract-local node.
type Turn = routing.Turn

// Leg covers an interval of global polyline indices, including fractional ends.
type Leg = routing.Leg

// Route reports the ordered legs, total distance in meters and expanded states.
type Route = routing.Route

// Router shares a read-only graph across Search, SearchLimit and Shape calls.
// WithLandmarks returns a new router with an additional index.
type Router = routing.Router

// Algorithm selects one distance search strategy.
type Algorithm = routing.Algorithm

const (
	Dijkstra      = routing.Dijkstra
	AStar         = routing.AStar
	ALT           = routing.ALT
	Bidirectional = routing.Bidirectional
	Weighted      = routing.Weighted
	Weight        = routing.Weight
)

var (
	ErrLimit       = routing.ErrLimit
	ErrAlgorithm   = routing.ErrAlgorithm
	ErrCoordinate  = routing.ErrCoordinate
	ErrSnap        = routing.ErrSnap
	ErrUnreachable = routing.ErrUnreachable
	ErrPath        = routing.ErrPath
	ErrLandmarks   = routing.ErrLandmarks
)

// Open indexes the extract for bike or car. Keep the mapped files unchanged
// for the process lifetime. Turn identifiers are local to this extract.
func Open(dir, mode string, bans []Turn) (*Router, error) {
	return routing.Open(dir, mode, bans)
}

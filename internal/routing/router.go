package routing

import (
	"errors"
	"fmt"
	"math"
)

// Router shares a read-only graph across queries. Open once per mode for
// the lifetime of the process. The mapped extract must remain unchanged.
type Router struct{ g *graph }

func Open(dir, mode string, bans []Turn) (*Router, error) {
	g, err := load(dir, mode)
	if err != nil {
		return nil, err
	}
	g.banned = make(map[Turn]bool, len(bans))
	for _, t := range bans {
		if int(t.Via) >= len(g.NodeAccess) {
			return nil, errors.New("invalid turn node")
		}
		var from, to bool
		for _, w := range g.Ways[g.NodePtr[t.Via]:g.NodePtr[t.Via+1]] {
			from = from || int(w) == t.From
			to = to || int(w) == t.To
		}
		if !from || !to {
			return nil, errors.New("turn ways do not share via node")
		}
		g.banned[t] = true
	}
	return &Router{g}, nil
}

func ValidPoint(p Point) bool { return math.Abs(p[0]) <= 180 && math.Abs(p[1]) <= 90 }

// Search snaps both endpoints and returns distance along the road geometry.
// The offsets from the input coordinates to the road are excluded.
func (r *Router) Search(src, dst Point, alg Algorithm) (Route, error) {
	return r.SearchLimit(src, dst, alg, 0)
}

// SearchLimit stops with ErrLimit after at most limit expansions. A
// nonpositive limit disables the cap. Exhaustion is not unreachability.
func (r *Router) SearchLimit(src, dst Point, alg Algorithm, limit int) (Route, error) {
	if !ValidPoint(src) || !ValidPoint(dst) {
		return Route{}, ErrCoordinate
	}
	a, ok := r.g.snap(src)
	if !ok {
		return Route{}, fmt.Errorf("source: %w", ErrSnap)
	}
	b, ok := r.g.snap(dst)
	if !ok {
		return Route{}, fmt.Errorf("destination: %w", ErrSnap)
	}
	return r.g.searchLimit(a, b, alg, limit)
}

func (g *graph) position(pos float64) Point {
	i := int(pos)
	if pos == float64(i) {
		return g.at(i)
	}
	return g.at(i).mix(g.at(i+1), pos-float64(i))
}

func (g *graph) junction(pos float64) uint32 {
	if float64(int(pos)) != pos {
		return none
	}
	return g.Nodes[int(pos)]
}

// Independently replay the geometry and turn sequence, including both halves
// of a bidirectional path. A leg cannot silently cross an intermediate node.
func (g *graph) valid(a, b match, r Route) bool {
	prev := g.endpoint(a)
	pos := a.pos()
	sum := 0.
	for _, l := range r.Legs {
		if !g.inBounds(l) {
			return false
		}
		d := 1
		if l.To < l.From {
			d = -1
		}
		if !g.allowed(l.Way, d) {
			return false
		}
		n := g.junction(l.From)
		if n == none {
			if prev.dir != 0 || prev.way != l.Way || l.From != pos {
				return false
			}
		} else if g.NodeAccess[n] == 0 || g.junction(pos) != n || !g.connects(prev, label{l.Way, int(l.From), d}, n) {
			return false
		}
		if n = g.junction(l.To); n != none && g.NodeAccess[n] == 0 {
			return false
		}
		p := g.position(l.From)
		dist := 0.
		for i := int(math.Floor(l.From*float64(d))) + 1; float64(i) < l.To*float64(d); i++ {
			if g.Nodes[i*d] != none {
				return false
			}
			q := g.at(i * d)
			dist += Distance(p, q)
			p = q
		}
		dist += Distance(p, g.position(l.To))
		if dist == 0 && g.junction(l.From) != none && g.junction(l.From) == g.junction(l.To) {
			return false
		}
		if !(math.Abs(l.Meters-dist) < 1e-5) {
			return false
		}
		sum += dist
		prev = label{l.Way, int(l.To), d}
		pos = l.To
	}
	same := prev.way == b.way && pos == b.pos()
	n := g.junction(pos)
	return (same || n != none && n == g.junction(b.pos())) && math.Abs(sum-r.Meters) < 1e-4
}

func (g *graph) inBounds(l Leg) bool {
	return !(l.Way < 0 || l.Way >= len(g.WayAccess) || l.From == l.To ||
		!(min(l.From, l.To) >= float64(g.PolyPtr[l.Way]) && max(l.From, l.To) <= float64(g.PolyPtr[l.Way+1]-1)))
}

// Shape returns the OSM way ID and coordinates of a leg in travel order.
func (r *Router) Shape(l Leg) (int64, []Point, error) {
	g := r.g
	if !g.inBounds(l) {
		return 0, nil, ErrPath
	}
	points := []Point{g.position(l.From)}
	if l.From < l.To {
		for i := int(math.Floor(l.From)) + 1; float64(i) < l.To; i++ {
			points = append(points, g.at(i))
		}
	} else {
		for i := int(math.Ceil(l.From)) - 1; float64(i) > l.To; i-- {
			points = append(points, g.at(i))
		}
	}
	return g.OSM[l.Way], append(points, g.position(l.To)), nil
}

// IndexStats reports immutable index sizes for the reproducible benchmarks.
type IndexStats struct{ Ways, Nodes, Landmarks, Entries int }

func Stats(r *Router) IndexStats {
	g := r.g
	stats := IndexStats{Ways: len(g.WayAccess), Nodes: len(g.NodeAccess), Landmarks: len(g.landmarks)}
	for _, l := range g.landmarks {
		stats.Entries += len(l.dist)
	}
	return stats
}

// CanSeed checks whether the snapped way reaches a landmark junction.
func CanSeed(r *Router, p Point) bool {
	m, ok := r.g.snap(p)
	return ok && len(r.g.neighbors(m)) > 0
}

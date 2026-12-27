// Package routing implements distance and time searches on shared road data.
package routing

import (
	"math"

	"wayrouter/internal/network"
)

type graph struct {
	network.Graph
	banned    map[Turn]bool
	landmarks []landmark
}

func load(dir, mode string) (*graph, error) {
	raw, err := network.Load(dir, mode)
	if err != nil {
		return nil, err
	}
	raw.IndexGrid(false)
	return &graph{Graph: *raw}, nil
}

// Point is a WGS84 longitude and latitude in degrees.
type Point [2]float64

const rad = math.Pi / 180
const meters = 6371008.8 * rad
const none = math.MaxUint32

func (g *graph) at(p int) Point { return Point{float64(g.Lng[p]), float64(g.Lat[p])} }

func (p Point) mix(q Point, t float64) Point {
	return Point{p[0] + (q[0]-p[0])*t, p[1] + (q[1]-p[1])*t}
}

func Distance(p, q Point) float64 {
	// Great-circle length of one consecutive pair of OSM shape points.
	a, b := math.Sin((q[1]-p[1])*rad/2), math.Sin((q[0]-p[0])*rad/2)
	return 2 * 6371008.8 * math.Asin(math.Min(1, math.Sqrt(a*a+b*b*math.Cos(p[1]*rad)*math.Cos(q[1]*rad))))
}

type match struct {
	way, seg  int
	p         Point
	offset, t float64
}

const snapRadius = 250.0

func (g *graph) snap(o Point) (match, bool) {
	best := match{way: -1, offset: snapRadius}
	g.projections(o, snapRadius, func(m match) {
		if m.offset < best.offset || m.offset == best.offset && m.way < best.way {
			best = m
		}
	})
	return best, best.way >= 0
}

// Report the closest accessible projection on each intersecting way.
// A way crossing several cells may be reported more than once.
func (g *graph) projections(o Point, radius float64, emit func(match)) {
	k := math.Cos(o[1] * rad)
	dx, dy := radius/(meters*k), radius/meters
	check := func(w int) {
		b := g.Boxes[4*w : 4*w+4]
		if float64(b[0]) > o[0]+dx || float64(b[2]) < o[0]-dx || float64(b[1]) > o[1]+dy || float64(b[3]) < o[1]-dy || g.WayAccess[w] == 0 {
			return
		}
		best := match{way: -1, offset: radius}
		for j := int(g.PolyPtr[w]); j+1 < int(g.PolyPtr[w+1]); j++ {
			p, q := g.at(j), g.at(j+1)
			x, y := (q[0]-p[0])*k, q[1]-p[1]
			if x == 0 && y == 0 {
				continue
			}
			t := max(0., min(1., ((o[0]-p[0])*k*x+(o[1]-p[1])*y)/(x*x+y*y)))
			if (t == 0 && g.Nodes[j] != none && g.NodeAccess[g.Nodes[j]] == 0) || (t == 1 && g.Nodes[j+1] != none && g.NodeAccess[g.Nodes[j+1]] == 0) {
				continue
			}
			s := p.mix(q, t)
			if d := Distance(o, s); d < best.offset {
				best = match{w, j, s, d, t}
			}
		}
		if best.way >= 0 {
			emit(best)
		}
	}
	if g.Grid == nil {
		for w := range g.WayAccess {
			check(w)
		}
	} else {
		g.Grid.Visit(max(-180., o[0]-dx), o[1]-dy, min(180., o[0]+dx), o[1]+dy, 0, func(w int) bool {
			check(w)
			return true
		})
	}
}

package routing

import (
	"container/heap"
	"errors"
	"fmt"
	"math"
)

var ErrLandmarks = errors.New("ALT requires landmarks and a finite positive radius")

// A landmark stores distances on the undirected relaxation of the graph.
// Truncating at a common radius preserves the triangle-inequality lower
// bound, even for nodes outside the table or in disconnected components.
type landmark struct {
	radius float64
	dist   map[uint32]float64
}

func (l landmark) distance(n uint32) float64 {
	if d, ok := l.dist[n]; ok {
		return d
	}
	return l.radius
}

type access struct {
	node uint32
	cost float64
}

// For an interior point, all paths from any junction must enter through
// one of these two neighbors. Ignore one-way and turn rules for this bound.
func (g *graph) neighbors(m match) []access {
	if n := g.junction(m.pos()); n != none {
		return []access{{n, 0}}
	}
	var result []access
	for _, d := range []int{1, -1} {
		if leg, k, ok := g.walk(m.way, m.pos(), m.p, d, match{way: -1}); ok {
			result = append(result, access{g.Nodes[k], leg.Meters})
		}
	}
	return result
}

type nodeQueue []access

func (q nodeQueue) Len() int           { return len(q) }
func (q nodeQueue) Less(i, j int) bool { return q[i].cost < q[j].cost }
func (q nodeQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *nodeQueue) Push(x any)        { *q = append(*q, x.(access)) }
func (q *nodeQueue) Pop() any          { i := len(*q) - 1; x := (*q)[i]; *q = (*q)[:i]; return x }

func (g *graph) buildLandmark(root uint32, radius float64) landmark {
	l := landmark{radius, map[uint32]float64{root: 0}}
	q := nodeQueue{{root, 0}}
	for len(q) > 0 {
		x := heap.Pop(&q).(access)
		if x.cost != l.dist[x.node] {
			continue
		}
		for j := g.NodePtr[x.node]; j < g.NodePtr[x.node+1]; j++ {
			w, k := g.Occurrence(j)
			if g.WayAccess[w] == 0 {
				continue
			}
			for _, d := range []int{1, -1} {
				leg, end, ok := g.walk(w, float64(k), g.at(k), d, match{way: -1})
				if !ok {
					continue
				}
				n, c := g.Nodes[end], x.cost+leg.Meters
				if c < l.distance(n) {
					l.dist[n] = c
					heap.Push(&q, access{n, c})
				}
			}
		}
	}
	return l
}

// WithLandmarks returns a new router sharing the extract. Each seed selects
// the closer accessible junction along its snapped way. Radius is in meters.
func (r *Router) WithLandmarks(seeds []Point, radius float64) (*Router, error) {
	if len(seeds) == 0 || !(radius > 0) || math.IsInf(radius, 1) {
		return nil, ErrLandmarks
	}
	g := *r.g
	g.landmarks = nil
	seen := map[uint32]bool{}
	for i, p := range seeds {
		if !ValidPoint(p) {
			return nil, ErrCoordinate
		}
		m, ok := g.snap(p)
		if !ok {
			return nil, fmt.Errorf("landmark %d: %w", i, ErrSnap)
		}
		ends := g.neighbors(m)
		if len(ends) == 0 {
			return nil, fmt.Errorf("landmark %d has no accessible junction: %w", i, ErrLandmarks)
		}
		best := ends[0]
		for _, a := range ends[1:] {
			if a.cost < best.cost {
				best = a
			}
		}
		if !seen[best.node] {
			seen[best.node] = true
			g.landmarks = append(g.landmarks, g.buildLandmark(best.node, radius))
		}
	}
	return &Router{&g}, nil
}

func (g *graph) landmarkTarget(goal match) []float64 {
	ends := g.neighbors(goal)
	target := make([]float64, len(g.landmarks))
	for i, l := range g.landmarks {
		v := l.radius
		for _, a := range ends {
			v = min(v, l.distance(a.node)+a.cost)
		}
		target[i] = v
	}
	return target
}

func (g *graph) lowerBound(at int, goal Point, target []float64) float64 {
	h := Distance(g.at(at), goal)
	for i, v := range target {
		h = max(h, math.Abs(g.landmarks[i].distance(g.Nodes[at])-v))
	}
	return h
}

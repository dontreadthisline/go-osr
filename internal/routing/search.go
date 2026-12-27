package routing

import (
	"container/heap"
	"errors"
	"math"
	"slices"
)

// Algorithm selects one search strategy. Weighted uses a fixed 1.25 bound.
type Algorithm string

const (
	Dijkstra      Algorithm = "dijkstra"
	AStar         Algorithm = "astar"
	ALT           Algorithm = "alt"
	Bidirectional Algorithm = "bidirectional"
	Weighted      Algorithm = "weighted"
	Weight                  = 1.25
)

var (
	ErrLimit       = errors.New("expansion limit reached")
	ErrAlgorithm   = errors.New("unknown search algorithm")
	ErrCoordinate  = errors.New("invalid longitude or latitude")
	ErrSnap        = errors.New("no accessible segment within snap radius")
	ErrUnreachable = errors.New("destination unreachable")
	ErrPath        = errors.New("inconsistent route")
)

// Turn forbids changing from From to To at Via. IDs are extract-local.
type Turn struct {
	From int
	Via  uint32
	To   int
}

// Leg covers an interval of global polyline indices, including fractional ends.
type Leg struct {
	Way              int
	From, To, Meters float64
}
type Route struct {
	Legs     []Leg
	Meters   float64
	Expanded int
}

// The way, occurrence and physical direction retain the incoming turn context.
// In the reverse frontier they describe the outgoing arc in forward travel.
// A root has dir=0 (no prior turn). at=-1 denotes a virtual endpoint.
type label struct{ way, at, dir int }
type trace struct {
	label
	cost, priority float64
	prev           *trace
	leg            Leg
}
type queue []*trace

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)        { *q = append(*q, x.(*trace)) }
func (q *queue) Pop() any          { n := len(*q) - 1; x := (*q)[n]; (*q)[n] = nil; *q = (*q)[:n]; return x }

func (g *graph) allowed(w, d int) bool {
	return g.WayAccess[w] != 0 && (g.OneWay[w] == 0 || (d < 0) == (g.Reverse[w] != 0))
}
func (m match) pos() float64 { return float64(m.seg) + m.t }
func (g *graph) endpoint(m match) label {
	at := -1
	if (m.t == 0 || m.t == 1) && g.Nodes[int(m.pos())] != none {
		at = int(m.pos())
	}
	return label{m.way, at, 0}
}
func (g *graph) connects(a, b label, n uint32) bool {
	if a.dir == 0 || b.dir == 0 {
		return true
	}
	if a.way == b.way && a.at == b.at {
		return a.dir == b.dir
	}
	return !g.banned[Turn{a.way, n, b.way}]
}

// Walk as far as the next junction or the virtual target. Shape points alone
// never enter the heap. A change of way must be followed by an actual arc.
func (g *graph) walk(w int, start float64, p Point, step int, goal match) (Leg, int, bool) {
	l := Leg{Way: w, From: start}
	i := int(math.Floor(start)) + 1
	if step < 0 {
		i = int(math.Ceil(start)) - 1
	}
	for ; i >= int(g.PolyPtr[w]) && i < int(g.PolyPtr[w+1]); i += step {
		n := g.Nodes[i]
		if w == goal.way && (goal.pos()-start)*float64(step) > 0 && (float64(i)-goal.pos())*float64(step) > 0 {
			l.To = goal.pos()
			l.Meters += Distance(p, goal.p)
			return l, -1, true
		}
		q := g.at(i)
		l.Meters += Distance(p, q)
		p = q
		if n != none && g.NodeAccess[n] == 0 {
			break
		}
		if n != none || (w == goal.way && float64(i) == goal.pos()) {
			l.To = float64(i)
			return l, i, true
		}
	}
	return Leg{}, 0, false
}

type frontier struct {
	start, goal match
	target      label
	sign        int
	scale       float64
	q           queue
	best        map[label]*trace
	atNode      map[uint32][]label
}

func (g *graph) frontier(a, b match, sign int, scale float64, dual bool) *frontier {
	f := &frontier{start: a, goal: b, target: g.endpoint(b), sign: sign, scale: scale, best: make(map[label]*trace)}
	if dual {
		f.atNode = make(map[uint32][]label)
	}
	root := &trace{label: g.endpoint(a)}
	f.push(g, root)
	return f
}
func (f *frontier) push(g *graph, t *trace) {
	if f.atNode != nil && t.at >= 0 && f.best[t.label] == nil {
		n := g.Nodes[t.at]
		f.atNode[n] = append(f.atNode[n], t.label)
	}
	f.best[t.label] = t
	heap.Push(&f.q, t)
}

func (g *graph) expand(f *frontier, x *trace, visit func(label, Leg, bool)) {
	scan := func(w, k int, s float64, p Point) {
		for _, d := range []int{1, -1} {
			if !g.allowed(w, d) {
				continue
			}
			next := label{w, k, d}
			if x.at >= 0 {
				a, b := x.label, next
				if f.sign < 0 {
					a, b = b, a
				}
				if !g.connects(a, b, g.Nodes[x.at]) {
					continue
				}
			}
			l, end, ok := g.walk(w, s, p, d*f.sign, f.goal)
			// A zero-length loop must not erase the incoming turn context.
			if !ok || (l.Meters == 0 && k >= 0 && end >= 0 && g.Nodes[k] == g.Nodes[end]) {
				continue
			}
			done := w == f.goal.way && l.To == f.goal.pos() ||
				f.target.at >= 0 && end >= 0 && g.Nodes[end] == g.Nodes[f.target.at]
			if f.sign < 0 {
				l.From, l.To = l.To, l.From
			}
			visit(label{w, end, d}, l, done)
		}
	}
	if x.at < 0 {
		scan(x.way, -1, f.start.pos(), f.start.p)
		return
	}
	n := g.Nodes[x.at]
	for j := g.NodePtr[n]; j < g.NodePtr[n+1]; j++ {
		w, k := g.Occurrence(j)
		scan(w, k, float64(k), g.at(k))
	}
}

func (g *graph) search(a, b match, alg Algorithm) (Route, error) {
	return g.searchLimit(a, b, alg, 0)
}

func (g *graph) searchLimit(a, b match, alg Algorithm, limit int) (Route, error) {
	scale := 0.
	var target []float64
	switch alg {
	case ALT:
		if len(g.landmarks) == 0 {
			return Route{}, ErrLandmarks
		}
		target = g.landmarkTarget(b)
		scale = 1
	case AStar:
		scale = 1
	case Weighted:
		scale = Weight
	case Dijkstra, Bidirectional:
	default:
		return Route{}, ErrAlgorithm
	}
	src, dst := g.endpoint(a), g.endpoint(b)
	if a.way == b.way && a.pos() == b.pos() || src.at >= 0 && dst.at >= 0 && g.Nodes[src.at] == g.Nodes[dst.at] {
		return Route{}, nil
	}
	dual := alg == Bidirectional
	forward := g.frontier(a, b, 1, scale, dual)
	var backward *frontier
	if dual {
		backward = g.frontier(b, a, -1, 0, true)
	}
	r := Route{Meters: math.Inf(1)}
	var left, right *trace
	improve := func(f *frontier, x, y *trace, c float64) {
		if c >= r.Meters {
			return
		}
		if f.sign < 0 {
			x, y = y, x
		}
		r.Meters, left, right = c, x, y
	}
	for len(forward.q) > 0 {
		f, other := forward, backward
		// Both frontiers index tentative arrivals by junction. A path cheaper
		// than the two queue minima would already have a compatible overlap.
		if dual {
			if len(backward.q) == 0 || forward.q[0].cost+backward.q[0].cost >= r.Meters {
				break
			}
			if backward.q[0].cost < forward.q[0].cost || (backward.q[0].cost == forward.q[0].cost && r.Expanded%2 != 0) {
				f, other = other, f
			}
		} else if f.q[0].priority >= r.Meters {
			break
		}
		x := heap.Pop(&f.q).(*trace)
		if f.best[x.label] != x {
			continue
		}
		if limit > 0 && r.Expanded >= limit {
			return Route{Expanded: r.Expanded}, ErrLimit
		}
		r.Expanded++
		g.expand(f, x, func(l label, leg Leg, done bool) {
			c := x.cost + leg.Meters
			if c >= r.Meters {
				return
			}
			if done {
				improve(f, &trace{label: l, cost: c, prev: x, leg: leg}, nil, c)
				return
			}
			if old := f.best[l]; old != nil && old.cost <= c {
				return
			}
			priority := c
			if f.scale != 0 {
				priority += f.scale * g.lowerBound(l.at, f.goal.p, target)
			}
			if priority >= r.Meters {
				return
			}
			t := &trace{l, c, priority, x, leg}
			f.push(g, t)
			if other != nil {
				n := g.Nodes[l.at]
				for _, key := range other.atNode[n] {
					a, b := l, key
					if f.sign < 0 {
						a, b = b, a
					}
					if g.connects(a, b, n) {
						y := other.best[key]
						improve(f, t, y, c+y.cost)
					}
				}
			}
		})
	}
	if math.IsInf(r.Meters, 1) {
		return r, ErrUnreachable
	}
	for t := left; t != nil && t.prev != nil; t = t.prev {
		r.Legs = append(r.Legs, t.leg)
	}
	slices.Reverse(r.Legs)
	for t := right; t != nil && t.prev != nil; t = t.prev {
		r.Legs = append(r.Legs, t.leg)
	}
	if !g.valid(a, b, r) {
		return Route{}, ErrPath
	}
	return r, nil
}

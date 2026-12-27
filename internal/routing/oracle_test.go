package routing

import (
	"errors"
	"math"
	"math/rand"
	"testing"

	"wayrouter/internal/network"
)

// Synthetic extracts use explicit occurrence lists, including closed ways.
func fixture(points []Point, ways ...[]int) *graph {
	g := &graph{Graph: network.Graph{PolyPtr: []int64{0}, WayPtr: []int64{0}, NodePtr: []int64{0}}, banned: map[Turn]bool{}}
	for w, way := range ways {
		g.WayAccess = append(g.WayAccess, 1)
		g.OneWay = append(g.OneWay, 0)
		g.Reverse = append(g.Reverse, 0)
		box := [4]float32{180, 90, -180, -90}
		for k, n := range way {
			p := points[n]
			x, y := float32(p[0]), float32(p[1])
			box = [4]float32{min(box[0], x), min(box[1], y), max(box[2], x), max(box[3], y)}
			g.Lng = append(g.Lng, x)
			g.Lat = append(g.Lat, y)
			g.Nodes = append(g.Nodes, uint32(n))
			g.ShapeOffsets = append(g.ShapeOffsets, uint32(k))
		}
		g.Boxes = append(g.Boxes, box[:]...)
		g.PolyPtr = append(g.PolyPtr, g.PolyPtr[w]+int64(len(way)))
		g.WayPtr = append(g.WayPtr, g.PolyPtr[w+1])
	}
	for n := range points {
		g.NodeAccess = append(g.NodeAccess, 1)
		for w, way := range ways {
			for k, m := range way {
				if n == m {
					g.Ways = append(g.Ways, uint32(w))
					g.Positions = append(g.Positions, uint32(k))
				}
			}
		}
		g.NodePtr = append(g.NodePtr, int64(len(g.Ways)))
	}
	g.landmarks = []landmark{g.buildLandmark(0, 6000)}
	return g
}

func (g *graph) sample(w, k int, t float64) match {
	i := int(g.PolyPtr[w]) + k
	return match{way: w, seg: i, t: t, p: g.at(i).mix(g.at(i+1), t)}
}

// Bellman-Ford over explicit directed edges of a grid. Each edge has its
// own way. No search heap, graph neighbor iterator or turn helper is reused.
func oracle(g *graph, edges [][]int, src, dst int) float64 {
	if src == dst {
		return 0
	}
	type arc struct {
		w, u, v int
		cost    float64
	}
	var arcs []arc
	for w, e := range edges {
		if g.WayAccess[w] == 0 || g.NodeAccess[e[0]] == 0 || g.NodeAccess[e[1]] == 0 {
			continue
		}
		c := Distance(g.at(2*w), g.at(2*w+1))
		if g.OneWay[w] == 0 || g.Reverse[w] == 0 {
			arcs = append(arcs, arc{w, e[0], e[1], c})
		}
		if g.OneWay[w] == 0 || g.Reverse[w] != 0 {
			arcs = append(arcs, arc{w, e[1], e[0], c})
		}
	}
	dist := make([]float64, len(arcs))
	for i, e := range arcs {
		dist[i] = math.Inf(1)
		if e.u == src {
			dist[i] = e.cost
		}
	}
	best := math.Inf(1)
	for range arcs {
		changed := false
		for i, e := range arcs {
			for j, p := range arcs {
				if p.v == e.u && p.w != e.w && !g.banned[Turn{p.w, uint32(e.u), e.w}] && dist[j]+e.cost < dist[i] {
					dist[i] = dist[j] + e.cost
					changed = true
				}
			}
			if e.v == dst {
				best = min(best, dist[i])
			}
		}
		if !changed {
			break
		}
	}
	return best
}

func TestAgainstOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(1228))
	var points []Point
	var edges [][]int
	for i := 0; i < 9; i++ {
		points = append(points, Point{116 + .001*float64(i%3), 40 + .001*float64(i/3)})
		if i%3 != 0 {
			edges = append(edges, []int{i - 1, i})
		}
		if i >= 3 {
			edges = append(edges, []int{i - 3, i})
		}
	}
	reachable, unreachable := 0, 0
	for trial := 0; trial < 50; trial++ {
		g := fixture(points, edges...)
		ends := map[int]match{}
		g.NodeAccess[rng.Intn(9)] = 0
		for w, e := range edges {
			g.OneWay[w] = byte(rng.Intn(2))
			g.Reverse[w] = byte(rng.Intn(2))
			if rng.Intn(9) == 0 {
				g.WayAccess[w] = 0
				continue
			}
			for k, n := range e {
				if g.NodeAccess[n] != 0 {
					ends[n] = g.sample(w, 0, float64(k))
				}
				for v := range edges {
					if rng.Intn(7) == 0 {
						g.banned[Turn{w, uint32(n), v}] = true
					}
				}
			}
		}
		g.landmarks = nil
		for _, n := range []uint32{0, 4, 8} {
			if g.NodeAccess[n] != 0 {
				g.landmarks = append(g.landmarks, g.buildLandmark(n, 250))
			}
		}
		for i, a := range ends {
			for j, b := range ends {
				want := oracle(g, edges, i, j)
				if math.IsInf(want, 1) {
					unreachable++
				} else {
					reachable++
				}
				for _, alg := range algorithms {
					r, err := g.search(a, b, alg)
					if math.IsInf(want, 1) && err == ErrUnreachable {
						continue
					}
					limit := want
					if alg == Weighted {
						limit *= Weight
					}
					if err != nil || r.Meters < want-1e-6 || r.Meters > limit+1e-6 {
						t.Fatalf("case %d %d->%d %s expected %v got %v err %v", trial, i, j, alg, want, r.Meters, err)
					}
				}
			}
		}
	}
	t.Logf("oracle pairs: %d reachable, %d disconnected", reachable, unreachable)
}

func TestClosedWay(t *testing.T) {
	g := fixture([]Point{{0, 0}, {1, 0}, {1, 1}, {0, 1}}, []int{0, 1, 2, 3, 0})
	g.OneWay[0] = 1
	a, b := g.sample(0, 3, .5), g.sample(0, 0, .5)
	for _, alg := range algorithms {
		r := mustRoute(t, g, a, b, alg)
		if len(r.Legs) != 2 || math.Abs(r.Meters-meters) > 1e-6 {
			t.Fatal(alg, r)
		}
		r.Legs[0].Meters++
		if g.valid(a, b, r) {
			t.Fatal("invalid length accepted")
		}
		g.NodeAccess[0] = 0
		if _, err := g.search(a, b, alg); err != ErrUnreachable {
			t.Fatal(alg, err)
		}
		g.NodeAccess[0] = 1
	}
}

func TestTurnAtJoin(t *testing.T) {
	g := fixture([]Point{{0, 0}, {1, 0}, {2, 0}, {1, 1}}, []int{0, 1}, []int{1, 2}, []int{1, 3})
	a, b := g.sample(0, 0, .2), g.sample(1, 0, .7)
	mid := g.sample(0, 0, 1)
	g.banned[Turn{0, 1, 1}] = true
	for _, alg := range algorithms {
		if _, err := g.search(a, b, alg); err != ErrUnreachable {
			t.Fatal(alg, err)
		}
		mustRoute(t, g, b, a, alg)
		mustRoute(t, g, mid, b, alg)
		mustRoute(t, g, b, mid, alg)
	}
}

func TestInput(t *testing.T) {
	g := fixture([]Point{{0, 0}, {.01, 0}}, []int{0, 1})
	g.IndexGrid(false)
	r := Router{g}
	for _, tc := range []struct {
		p   Point
		err error
	}{
		{Point{math.NaN(), 0}, ErrCoordinate}, {Point{0, math.Inf(1)}, ErrCoordinate},
		{Point{181, 0}, ErrCoordinate}, {Point{0, 91}, ErrCoordinate},
		{Point{1, 2}, ErrSnap}, {Point{}, ErrAlgorithm},
	} {
		if _, err := r.Search(Point{}, tc.p, "bad"); !errors.Is(err, tc.err) {
			t.Fatal(tc, err)
		}
	}
	for _, alg := range algorithms {
		route, err := r.Search(Point{.009, 0}, Point{.002, 0}, alg)
		if err != nil || math.Abs(route.Meters-.007*meters) > 1e-6 {
			t.Fatal(route, err)
		}
	}
}

func TestDegenerateAndLimit(t *testing.T) {
	g := fixture([]Point{{0, 0}, {.01, 0}, {.02, 0}}, []int{0, 1}, []int{1, 2}, []int{1, 1})
	g.OSM = []int64{11, 12, 13}
	a, b := g.sample(0, 0, .2), g.sample(1, 0, .7)
	g.banned[Turn{0, 1, 1}] = true
	router := Router{g}
	for _, alg := range algorithms {
		if _, err := g.search(a, b, alg); err != ErrUnreachable {
			t.Fatal("turn via empty loop", alg, err)
		}
		if r, err := router.SearchLimit(b.p, a.p, alg, 1); err != ErrLimit || r.Expanded != 1 {
			t.Fatal("limit", alg, err, r)
		}
		r := mustRoute(t, g, b, a, alg)
		id, pts, err := router.Shape(r.Legs[0])
		if err != nil || id != 12 || len(pts) != 2 || pts[0][0] <= pts[1][0] {
			t.Fatal("shape", id, pts, err)
		}
	}
	if _, _, err := router.Shape(Leg{Way: 0, From: math.NaN()}); err != ErrPath {
		t.Fatal(err)
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

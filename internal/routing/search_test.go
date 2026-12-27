package routing

import (
	"math"
	"testing"

	"wayrouter/internal/network"
)

var baseAlgorithms = []Algorithm{Dijkstra, AStar, Bidirectional, Weighted}
var algorithms = append(baseAlgorithms, ALT)

func mustRoute(t *testing.T, g *graph, a, b match, alg Algorithm) Route {
	t.Helper()
	r, err := g.search(a, b, alg)
	if err != nil {
		t.Fatalf("%s: %v", alg, err)
	}
	return r
}

func TestWayLabels(t *testing.T) {
	// Two roads with two intersections. The through road bends considerably.
	g := graph{Graph: network.Graph{Lng: []float32{0, 1, 2, 3, 4, 1, 3}, Lat: []float32{0, 0, 2, 0, 0, 0, 0},
		Nodes: []uint32{none, 0, none, 1, none, 0, 1}, NodeAccess: []byte{1, 1}, WayAccess: []byte{1, 1},
		PolyPtr: []int64{0, 5, 7}, Ways: []uint32{0, 1, 0, 1}, Positions: []uint32{0, 0, 1, 1},
		NodePtr: []int64{0, 2, 4}, WayPtr: []int64{0, 2, 4}, ShapeOffsets: []uint32{1, 3, 0, 1},
		OneWay: []byte{1, 1}, Reverse: []byte{0, 0}}}
	g.landmarks = []landmark{g.buildLandmark(0, 3*meters)}
	a := match{way: 0, seg: 0, t: .5, p: Point{.5, 0}}
	b := match{way: 0, seg: 3, t: .5, p: Point{3.5, 0}}
	for _, alg := range algorithms {
		x := mustRoute(t, &g, a, b, alg)
		if len(x.Legs) != 3 || x.Legs[1].Way != 1 || math.Abs(x.Meters-3*meters) > 1e-6 {
			t.Fatal(x)
		}
		if r, err := g.search(b, a, alg); err != ErrUnreachable || !math.IsInf(r.Meters, 1) {
			t.Fatal("oneway")
		}
		if mustRoute(t, &g, a, a, alg).Meters != 0 {
			t.Fatal("identity")
		}
		g.banned = map[Turn]bool{{0, 0, 1}: true}
		y := mustRoute(t, &g, a, b, alg)
		if len(y.Legs) != 3 || y.Legs[1].Way != 0 || y.Meters <= x.Meters {
			t.Fatal(y)
		}
		g.banned = nil
		g.Reverse[0], g.Reverse[1] = 1, 1
		if math.Abs(mustRoute(t, &g, b, a, alg).Meters-x.Meters) > 1e-6 {
			t.Fatal("reverse")
		}
		g.Reverse[0], g.Reverse[1] = 0, 0
	}
}

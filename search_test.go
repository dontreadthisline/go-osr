package wayrouter

import (
	"math"
	"os"
	"testing"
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

func TestReal(t *testing.T) {
	dir := os.Getenv("OSR_DATA")
	if dir == "" {
		t.Skip("set OSR_DATA")
	}
	for _, mode := range []string{"bike", "car"} {
		g, e := load(dir, mode)
		if e != nil {
			t.Fatal(e)
		}
		indexed, err := (&Router{g}).WithLandmarks(benchmarkSeeds, benchmarkRadius)
		check(t, err)
		g = indexed.g
		a, ok := g.snap(Point{116.412684, 40.066612})
		if !ok {
			t.Fatal("source")
		}
		b, ok := g.snap(Point{116.424167, 40.070428})
		if !ok {
			t.Fatal("goal")
		}
		for _, alg := range algorithms {
			r := mustRoute(t, g, a, b, alg)
			if math.Abs(r.Meters-1522.65) > .01 {
				t.Fatal(mode, alg, r.Meters)
			}
			t.Log(mode, alg, r.Meters, len(r.Legs), r.Expanded)
		}
	}
}

func TestWayLabels(t *testing.T) {
	// Two roads with two intersections. The through road bends considerably.
	g := graph{lng: []float32{0, 1, 2, 3, 4, 1, 3}, lat: []float32{0, 0, 2, 0, 0, 0, 0},
		nodes: []uint32{none, 0, none, 1, none, 0, 1}, node: []byte{1, 1}, way: []byte{1, 1},
		polyPtr: []int64{0, 5, 7}, ways: []uint32{0, 1, 0, 1}, positions: []uint32{0, 0, 1, 1},
		nodePtr: []int64{0, 2, 4}, wayPtr: []int64{0, 2, 4}, points: []uint32{1, 3, 0, 1},
		oneway: []byte{1, 1}, reverse: []byte{0, 0}}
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
		g.reverse[0], g.reverse[1] = 1, 1
		if math.Abs(mustRoute(t, &g, b, a, alg).Meters-x.Meters) > 1e-6 {
			t.Fatal("reverse")
		}
		g.reverse[0], g.reverse[1] = 0, 0
	}
}

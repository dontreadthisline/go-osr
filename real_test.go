package wayrouter

import (
	"math"
	"os"
	"testing"
)

var baseAlgorithms = []Algorithm{Dijkstra, AStar, Bidirectional, Weighted}
var algorithms = append(baseAlgorithms, ALT)

func TestReal(t *testing.T) {
	dir := os.Getenv("OSR_DATA")
	if dir == "" {
		t.Skip("set OSR_DATA")
	}
	for _, mode := range []string{"bike", "car"} {
		router, err := Open(dir, mode, nil)
		check(t, err)
		indexed, err := router.WithLandmarks(benchmarkSeeds, benchmarkRadius)
		check(t, err)
		for _, alg := range algorithms {
			r, err := indexed.Search(Point{116.412684, 40.066612}, Point{116.424167, 40.070428}, alg)
			check(t, err)
			for _, leg := range r.Legs {
				_, shape, err := indexed.Shape(leg)
				check(t, err)
				if len(shape) < 2 {
					t.Fatal("missing shape", leg)
				}
			}
			if math.Abs(r.Meters-1522.65) > .01 {
				t.Fatal(mode, alg, r.Meters)
			}
			t.Log(mode, alg, r.Meters, len(r.Legs), r.Expanded)
		}
	}
}

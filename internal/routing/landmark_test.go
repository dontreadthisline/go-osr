package routing

import (
	"errors"
	"math"
	"testing"
)

func TestLandmarkBounds(t *testing.T) {
	// A U-shaped road. The straight-line bound across the gap is weak.
	g := fixture([]Point{{0, 0}, {0, .01}, {.001, .01}, {.001, 0}}, []int{0, 1, 2, 3})
	g.landmarks = nil
	r := &Router{g}
	a, b := g.sample(0, 0, 0), g.sample(0, 2, .75)
	if _, err := r.Search(a.p, b.p, ALT); err != ErrLandmarks {
		t.Fatal(err)
	}
	for _, radius := range []float64{0, math.NaN(), math.Inf(1)} {
		if _, err := r.WithLandmarks([]Point{a.p}, radius); err != ErrLandmarks {
			t.Fatal(radius, err)
		}
	}
	if _, err := r.WithLandmarks([]Point{{2, 2}}, 500); !errors.Is(err, ErrSnap) {
		t.Fatal(err)
	}
	for _, radius := range []float64{1200, 3000} {
		indexed, err := r.WithLandmarks([]Point{a.p, a.p}, radius)
		check(t, err)
		if len(indexed.g.landmarks) != 1 || len(g.landmarks) != 0 {
			t.Fatal("landmark isolation")
		}
		want := mustRoute(t, g, a, b, Dijkstra).Meters
		h := indexed.g.lowerBound(0, b.p, indexed.g.landmarkTarget(b))
		if math.Abs(h-min(radius, want)) > 1e-6 || h <= Distance(a.p, b.p) {
			t.Fatal(radius, h, want)
		}
		got, err := indexed.Search(a.p, b.p, ALT)
		check(t, err)
		if math.Abs(got.Meters-want) > 1e-6 {
			t.Fatal(got, want)
		}
	}
}

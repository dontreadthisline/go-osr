package wayrouter_test

import (
	"errors"
	"math"
	"testing"

	"wayrouter"
	"wayrouter/internal/testnet"
)

// Exercise the root import exactly as a library caller would, without a
// regional extract or access to the implementation of Router.
func TestDistanceAPI(t *testing.T) {
	dir := testnet.Write(t, nil)
	a, b := wayrouter.Point{.0005, 0}, wayrouter.Point{.0055, 0}
	router, err := wayrouter.Open(dir, "car", nil)
	if err != nil {
		t.Fatal(err)
	}
	indexed, err := router.WithLandmarks([]wayrouter.Point{a}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := router.Search(a, b, wayrouter.ALT); !errors.Is(err, wayrouter.ErrLandmarks) {
		t.Fatalf("unindexed router returned %v", err)
	}
	for _, alg := range []wayrouter.Algorithm{wayrouter.Dijkstra, wayrouter.AStar, wayrouter.Bidirectional, wayrouter.Weighted, wayrouter.ALT} {
		route, err := indexed.SearchLimit(a, b, alg, 100)
		if err != nil || len(route.Legs) != 3 || math.Abs(route.Meters-648.09) > .02 {
			t.Fatalf("%s: %+v, %v", alg, route, err)
		}
		id, shape, err := indexed.Shape(route.Legs[1])
		if err != nil || id != 22 || len(shape) != 3 || shape[1][1] <= 0 {
			t.Fatalf("%s: way %d, shape %v, %v", alg, id, shape, err)
		}
	}
	banned, err := wayrouter.Open(dir, "car", []wayrouter.Turn{{From: 0, Via: 1, To: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := banned.Search(a, b, wayrouter.AStar); !errors.Is(err, wayrouter.ErrUnreachable) {
		t.Fatalf("forbidden turn returned %v", err)
	}
}

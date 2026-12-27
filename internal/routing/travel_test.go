package routing

import (
	"context"
	"testing"

	"wayrouter/internal/testnet"
)

func testNetwork(t *testing.T) *Network {
	t.Helper()
	dir := testnet.Write(t, nil)
	n, err := OpenNetwork(dir, dir)
	check(t, err)
	return n
}

func TestAPILevels(t *testing.T) {
	n := testNetwork(t)
	n.FromLevel, n.ToLevel = make([]byte, 3), make([]byte, 3)
	n.Steps, n.Ramp = make([]byte, 3), make([]byte, 3)
	n.NodeElevator = make([]byte, 4)
	p := routeSearch{Network: n, profile: "foot", g: n.modes["foot"]}
	n.FromLevel[1], n.ToLevel[1] = 33, 37
	if p.nextLevels(1, 1, 37, true) != 0 {
		t.Fatal("crossed floors")
	}
	n.Steps[1] = 1
	if p.nextLevels(1, 1, 33, true) != 1<<37 {
		t.Fatal("stairs")
	}
	n.Steps[1], n.Ramp[1] = 0, 1
	if p.nextLevels(1, 1, 37, true) != 1<<33 || p.nextLevels(1, 1, 41, true) != 0 {
		t.Fatal("ramp")
	}
	n.NodeElevator[1] = 1
	n.MultiLevel = []byte{0, 1, 0, 0}
	n.ElevNodes = []uint32{1}
	n.ElevBits = []uint64{1<<33 | 1<<37 | 1<<41}
	if p.nextLevels(1, 1, 33, true) != n.ElevBits[0] {
		t.Fatal("elevator")
	}
}

func TestAPIFallback(t *testing.T) {
	n := testNetwork(t)
	g := n.modes["car"]
	g.OneWay = []byte{1, 1, 0}
	search := routeSearch{Network: n, g: g, profile: "car", remaining: 1, maxCost: 3600}
	origin := candidate{links: []accessLeg{{at: 1, cost: 1}}}
	goals := []candidate{{links: []accessLeg{{at: 0}}}, {links: []accessLeg{{at: 1, cost: 2}}}}
	_, end, err := search.shortest(context.Background(), origin, goals, Location{}, 10)
	if err != nil || end.at != 1 {
		t.Fatal(end, err)
	}
}

func TestAlternativeArms(t *testing.T) {
	n := testNetwork(t)
	r := routeSearch{Network: n, profile: "car", g: n.modes["car"]}
	// Approach from a different road with no excluded return arm.
	a := r.alternatives(1, 0, arm{2, 1}, arm{})
	if len(a) != 1 || a[0].WayID != 11 || a[0].Heading != 270 {
		t.Fatal(a)
	}
	r.g.NodeAccess = []byte{0, 1, 1, 1}
	if a := r.alternatives(1, 0, arm{2, 1}, arm{}); len(a) != 0 {
		t.Fatal(a)
	}
	if a := r.alternatives(2, 0, arm{5, 1}, arm{}); len(a) != 0 {
		t.Fatal("against traffic", a)
	}
	r.profile, r.g = "foot", n.modes["foot"]
	a = r.alternatives(2, 0, arm{5, 1}, arm{})
	if len(a) != 1 || a[0].Destination != "西" || a[0].Heading != 315 {
		t.Fatal(a)
	}
	r.FromLevel = []byte{0, 36, 0}
	if a := r.alternatives(2, 34, arm{5, 1}, arm{}); len(a) != 0 {
		t.Fatal("wrong level", a)
	}
}

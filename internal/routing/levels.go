package routing

import (
	"math"
	"slices"
)

func levelCode(v float64) byte { return byte(math.RoundToEven((max(-8., min(7.5, v))+8)*4)) + 1 }

func (n *Network) elevatorLevels(node uint32) uint64 {
	if n.NodeElevator[node] == 0 {
		return 0
	}
	if n.MultiLevel[node] == 0 {
		return 1<<n.NodeFrom[node] | 1<<n.NodeTo[node]
	}
	if i, ok := slices.BinarySearch(n.ElevNodes, node); ok {
		return n.ElevBits[i]
	}
	return 0
}

func covers(mask uint64, lvl byte) bool {
	return mask != 0 && (lvl == 0 || mask&(1<<lvl) != 0)
}

func (t *routeSearch) pedestrian() bool {
	return t.profile == "foot" || t.profile == "wheelchair"
}

// A bit per possible level. Code zero represents an unspecified floor.
func (t *routeSearch) nextLevels(node uint32, w int, current byte, arriving bool) uint64 {
	if !t.pedestrian() {
		return 1
	}
	lift := t.elevatorLevels(node)
	if arriving && covers(lift, current) {
		return lift
	}
	a, b := t.FromLevel[w], t.ToLevel[w]
	if t.Steps[w] != 0 || t.Ramp[w] != 0 {
		switch {
		case a == 0 && b == 0:
			return 1
		case current == 0 && a == 33, current == a && current != 0:
			return 1 << b
		case current == 0, current == b:
			return 1 << a
		default:
			return 0
		}
	}
	if t.Elevator[w] != 0 && t.g.WayPtr[w] < t.g.WayPtr[w+1] && covers(t.elevatorLevels(t.WayNodes[t.g.WayPtr[w]]), current) {
		return 1 << current
	}
	if current == 0 || a == 0 || a == current || covers(lift, a) && covers(lift, current) {
		return 1 << a
	}
	return 0
}

package routing

import "wayrouter/internal/network"

// Network shares immutable attributes and prepared graphs across requests.
type Network struct {
	network.Columns
	modes map[string]*graph
}

func OpenNetwork(dir, navDir string) (*Network, error) {
	raw, err := network.LoadExtract(dir, navDir)
	if err != nil {
		return nil, err
	}
	n := &Network{Columns: raw.Columns, modes: make(map[string]*graph, len(raw.Modes))}
	for profile, view := range raw.Modes {
		n.modes[profile] = &graph{Graph: *view}
	}
	return n, nil
}

func level(code byte) float64 {
	if code == 0 {
		return 0
	}
	return float64(code-1)/4 - 8
}

// Size reports the number of ways and junctions in the shared extract.
func (n *Network) Size() (ways, nodes int) {
	g := n.modes["car"]
	return len(g.WayAccess), len(g.NodeAccess)
}

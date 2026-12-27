package wayrouter

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// One spatial index covers all ways, including those only needed by /graph.
// Profile views share the shape and adjacency maps, never mutable query state.
type network struct {
	nav                                     *navData
	modes                                   map[string]*graph
	names                                   []string
	nameIndex                               []int32
	foot, big, quiet, sidewalk, destination []byte
	steps, elevator, ramp, platform         []byte
	from, to, nodeElevator                  []byte
	speed                                   []uint16
	nodeFrom, nodeTo, multi                 []byte
	elevNodes, wayNodes                     []uint32
	elevBits                                []uint64
	component, distances, refs              []uint32
	distPtr                                 []int64
	nodeLng, nodeLat                        []float32
	kinds, levels                           []byte
	platformNames                           [][]string
}

func loadColumn[T byte | uint16 | int32 | uint32 | uint64 | int64 | float32](dir, name, dtype string, n int, dst *[]T) error {
	v, err := array[T](dir, name, dtype)
	if err != nil {
		return err
	}
	if n >= 0 && len(v) != n {
		return fmt.Errorf("%s: expected %d values, got %d", name, n, len(v))
	}
	*dst = v
	return nil
}

func openNetwork(dir string) (*network, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m struct {
		Version   int        `json:"format_version"`
		Ways      int        `json:"n_ways"`
		Nodes     int        `json:"n_nodes"`
		Names     []string   `json:"names"`
		Platforms [][]string `json:"platform_names"`
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	car, err := loadRaw(dir, "car")
	if err != nil {
		return nil, err
	}
	nw, nn, np := len(car.way), len(car.node), len(m.Platforms)
	if m.Version != 1 || m.Ways != nw || m.Nodes != nn {
		return nil, errors.New("manifest does not match extract")
	}
	n := network{names: m.Names, platformNames: m.Platforms}
	bike, foot := *car, *car
	flags := []struct {
		name  string
		data  *[]byte
		count int
	}{
		{"way_foot", &n.foot, nw}, {"way_bike", &bike.way, nw}, {"way_oneway_bike", &bike.oneway, nw},
		{"node_multi_level", &n.multi, nn}, {"node_bike", &bike.node, nn}, {"node_foot", &foot.node, nn}, {"node_elevator", &n.nodeElevator, nn},
		{"way_big_street", &n.big, nw}, {"way_motor_vehicle_no", &n.quiet, nw}, {"way_sidewalk_separate", &n.sidewalk, nw},
		{"way_is_destination", &n.destination, nw}, {"way_steps", &n.steps, nw}, {"way_elevator", &n.elevator, nw},
		{"way_ramp", &n.ramp, nw}, {"way_is_platform", &n.platform, nw},
	}
	for _, f := range flags {
		if err := loadColumn(dir, f.name, "|b1", f.count, f.data); err != nil {
			return nil, err
		}
	}
	if err := loadColumn(dir, "way_name_idx", "<i4", nw, &n.nameIndex); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_speed_kmh", "<u2", nw, &n.speed); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_from_level", "|u1", nw, &n.from); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_to_level", "|u1", nw, &n.to); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_component", "<u4", nw, &n.component); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_dist_ptr", "<i8", nw+1, &n.distPtr); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_dist_data", "<u4", int(n.distPtr[nw]), &n.distances); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_lng", "<f4", nn, &n.nodeLng); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_lat", "<f4", nn, &n.nodeLat); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "platform_kind", "|u1", np, &n.kinds); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "platform_level", "|u1", np, &n.levels); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "platform_ref", "<u4", np, &n.refs); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_nodes_data", "<u4", len(car.points), &n.wayNodes); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_from_level", "|u1", nn, &n.nodeFrom); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_to_level", "|u1", nn, &n.nodeTo); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "elev_node", "<u4", -1, &n.elevNodes); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "elev_bits", "<u8", len(n.elevNodes), &n.elevBits); err != nil {
		return nil, err
	}
	car.indexGrid(true)

	bike.nearby, foot.nearby = car.nearby, car.nearby
	foot.way, foot.oneway = make([]byte, nw), make([]byte, nw)
	chair := foot
	chair.way = make([]byte, nw)
	for i, v := range n.foot {
		foot.way[i] = v | bike.way[i]
		if n.steps[i] == 0 {
			chair.way[i] = foot.way[i]
		}
	}
	n.modes = map[string]*graph{"car": car, "bike": &bike, "foot": &foot, "wheelchair": &chair}
	return &n, nil
}

func (n *network) name(w int) string {
	i := n.nameIndex[w]
	if i < 0 || int(i) >= len(n.names) {
		return ""
	}
	return n.names[i]
}

func level(code byte) float64 {
	if code == 0 {
		return 0
	}
	return float64(code-1)/4 - 8
}

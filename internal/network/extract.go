package network

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Extract holds the mode-specific views of a shared grid and road geometry.
type Extract struct {
	Modes map[string]*Graph
	Columns
}

// Columns contains shared attributes. Treat all mapped slices as read-only.
type Columns struct {
	nav                                                          *navData
	names                                                        []string
	nameIndex                                                    []int32
	FootAccess, BigStreet, MotorVehicleNo, Sidewalk, Destination []byte
	Steps, Elevator, Ramp, Platform                              []byte
	FromLevel, ToLevel, NodeElevator                             []byte
	SpeedKMH                                                     []uint16
	NodeFrom, NodeTo, MultiLevel                                 []byte
	ElevNodes, WayNodes                                          []uint32
	ElevBits                                                     []uint64
	Component, Distances, PlatformRefs                           []uint32
	DistPtr                                                      []int64
	NodeLng, NodeLat                                             []float32
	PlatformKinds, PlatformLevels                                []byte
	PlatformNames                                                [][]string
}

// LoadExtract validates the manifest, builds all four profiles and optionally
// checks a navigation sidecar against the ordered OSM way IDs.
func LoadExtract(dir, navDir string) (*Extract, error) {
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
	car, err := Load(dir, "car")
	if err != nil {
		return nil, err
	}

	nw, nn, np := len(car.WayAccess), len(car.NodeAccess), len(m.Platforms)
	if m.Version != 1 || m.Ways != nw || m.Nodes != nn {
		return nil, errors.New("manifest does not match extract")
	}
	var n Extract
	n.names, n.PlatformNames = m.Names, m.Platforms
	bike, foot := *car, *car
	flags := []struct {
		name  string
		data  *[]byte
		count int
	}{
		{"way_foot", &n.FootAccess, nw}, {"way_bike", &bike.WayAccess, nw}, {"way_oneway_bike", &bike.OneWay, nw},
		{"node_multi_level", &n.MultiLevel, nn}, {"node_bike", &bike.NodeAccess, nn}, {"node_foot", &foot.NodeAccess, nn}, {"node_elevator", &n.NodeElevator, nn},
		{"way_big_street", &n.BigStreet, nw}, {"way_motor_vehicle_no", &n.MotorVehicleNo, nw}, {"way_sidewalk_separate", &n.Sidewalk, nw},
		{"way_is_destination", &n.Destination, nw}, {"way_steps", &n.Steps, nw}, {"way_elevator", &n.Elevator, nw},
		{"way_ramp", &n.Ramp, nw}, {"way_is_platform", &n.Platform, nw},
	}
	for _, f := range flags {
		if err := loadColumn(dir, f.name, "|b1", f.count, f.data); err != nil {
			return nil, err
		}
	}
	if err := loadColumn(dir, "way_name_idx", "<i4", nw, &n.nameIndex); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_speed_kmh", "<u2", nw, &n.SpeedKMH); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_from_level", "|u1", nw, &n.FromLevel); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_to_level", "|u1", nw, &n.ToLevel); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_component", "<u4", nw, &n.Component); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_dist_ptr", "<i8", nw+1, &n.DistPtr); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_dist_data", "<u4", int(n.DistPtr[nw]), &n.Distances); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_lng", "<f4", nn, &n.NodeLng); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_lat", "<f4", nn, &n.NodeLat); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "platform_kind", "|u1", np, &n.PlatformKinds); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "platform_level", "|u1", np, &n.PlatformLevels); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "platform_ref", "<u4", np, &n.PlatformRefs); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "way_nodes_data", "<u4", len(car.ShapeOffsets), &n.WayNodes); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_from_level", "|u1", nn, &n.NodeFrom); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "node_to_level", "|u1", nn, &n.NodeTo); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "elev_node", "<u4", -1, &n.ElevNodes); err != nil {
		return nil, err
	}
	if err := loadColumn(dir, "elev_bits", "<u8", len(n.ElevNodes), &n.ElevBits); err != nil {
		return nil, err
	}
	car.IndexGrid(true)

	bike.Grid, foot.Grid = car.Grid, car.Grid
	foot.WayAccess, foot.OneWay = make([]byte, nw), make([]byte, nw)
	chair := foot
	chair.WayAccess = make([]byte, nw)
	for i, v := range n.FootAccess {
		foot.WayAccess[i] = v | bike.WayAccess[i]
		if n.Steps[i] == 0 {
			chair.WayAccess[i] = foot.WayAccess[i]
		}
	}
	n.Modes = map[string]*Graph{"car": car, "bike": &bike, "foot": &foot, "wheelchair": &chair}
	if navDir != "" {
		if err := n.loadNavigation(navDir); err != nil {
			return nil, err
		}
	}
	return &n, nil
}

func (n *Columns) Name(w int) string {
	i := n.nameIndex[w]
	if i < 0 || int(i) >= len(n.names) {
		return ""
	}
	return n.names[i]
}

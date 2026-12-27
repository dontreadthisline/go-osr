// Package testnet builds a tiny on-disk extract for routing and HTTP tests.
package testnet

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Write creates three ways and four junctions. The middle way has a bend
// between junctions. The endpoints match only the outer ways within 100 m.
// Overrides apply to a fresh extract, never to memory-mapped columns.
func Write(t testing.TB, overrides map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", []byte(`{"format_version":1,"n_ways":3,"n_nodes":4,"names":["弯路"]}`))
	column := func(name, dtype string, v any) string {
		t.Helper()
		var buf bytes.Buffer
		fmt.Fprintf(&buf, "\x93NUMPY\x01\x00\x76\x00%-117s\n", fmt.Sprintf("{'descr': '%s', 'fortran_order': False, 'shape': (%d,), }", dtype, reflect.ValueOf(v).Len()))
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
		write(name+".npy", buf.Bytes())
		return fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()[128:]))
	}
	flags := map[string][]byte{
		"way_car": {1, 1, 1}, "way_bike": {1, 1, 1}, "way_foot": {1, 1, 1},
		"node_car": {1, 1, 1, 1}, "node_bike": {1, 1, 1, 1}, "node_foot": {1, 1, 1, 1},
		"way_oneway_car": {0, 1, 0}, "way_oneway_bike": {0, 1, 0},
		"node_multi_level": make([]byte, 4), "node_elevator": make([]byte, 4),
	}
	for _, name := range []string{"oneway_reverse", "big_street", "motor_vehicle_no", "sidewalk_separate", "is_destination", "steps", "elevator", "ramp", "is_platform"} {
		flags["way_"+name] = make([]byte, 3)
	}
	for name, v := range overrides {
		flags[name] = v
	}
	for name, v := range flags {
		column(name, "|b1", v)
	}
	for _, name := range []string{"from_level", "to_level"} {
		column("way_"+name, "|u1", make([]byte, 3))
		column("node_"+name, "|u1", make([]byte, 4))
	}
	column("poly_lng", "<f4", []float32{0, .002, .002, .003, .004, .004, .006})
	column("poly_lat", "<f4", []float32{0, 0, 0, .001, 0, 0, 0})
	column("node_lng", "<f4", []float32{0, .002, .004, .006})
	column("node_lat", "<f4", make([]float32, 4))
	column("way_bbox", "<f4", []float32{0, 0, .002, 0, .002, 0, .004, .001, .004, 0, .006, 0})
	column("poly_node", "<u4", []uint32{0, 1, 1, ^uint32(0), 2, 2, 3})
	column("poly_ptr", "<i8", []int64{0, 2, 5, 7})
	column("way_nodes_ptr", "<i8", []int64{0, 2, 4, 6})
	column("way_nodes_data", "<u4", []uint32{0, 1, 1, 2, 2, 3})
	column("node_ways_ptr", "<i8", []int64{0, 1, 3, 5, 6})
	column("node_ways_data", "<u4", []uint32{0, 0, 1, 1, 2, 2})
	column("node_in_way_data", "<u4", []uint32{0, 1, 0, 1, 0, 1})
	column("way_node_point_data", "<u4", []uint32{0, 1, 0, 2, 0, 1})
	column("way_name_idx", "<i4", []int32{-1, 0, -1})
	column("way_speed_kmh", "<u2", []uint16{36, 36, 36})
	column("way_component", "<u4", make([]uint32, 3))
	column("way_dist_ptr", "<i8", []int64{0, 1, 2, 3})
	column("way_dist_data", "<u4", []uint32{222, 315, 222})
	column("elev_node", "<u4", []uint32{})
	column("elev_bits", "<u8", []uint64{})
	column("platform_ref", "<u4", []uint32{})
	column("platform_kind", "|u1", []byte{})
	column("platform_level", "|u1", []byte{})
	ways := column("way_osm_id", "<i8", []int64{11, 22, 33})
	codes := column("nav_code", "<u4", []uint32{0, 1, 0})
	write("nav.json", []byte(fmt.Sprintf(`{"version":1,"way_sha256":"%s","code_sha256":"%s","rows":[{},{"highway":"trunk_link","ref":"G1","forward":"东","backward":"西"}]}`, ways, codes)))
	return dir
}

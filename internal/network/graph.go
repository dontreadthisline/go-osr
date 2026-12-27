package network

import (
	"errors"
	"math"
)

// Graph holds one mode’s read-only view of the extract. Copies share slices.
type Graph struct {
	Lng, Lat, Boxes                        []float32
	Nodes, Ways, Positions, ShapeOffsets   []uint32
	PolyPtr, NodePtr, WayPtr               []int64
	Reverse, WayAccess, NodeAccess, OneWay []byte
	Grid                                   Grid
	OSM                                    []int64
}

func Load(dir, mode string) (*Graph, error) {
	if mode != "bike" && mode != "car" {
		return nil, errors.New("invalid mode")
	}
	var err error
	// Stop loading after the first missing or incompatible array.
	var g Graph
	for _, a := range []struct {
		name string
		dst  any
	}{
		{"way_" + mode, &g.WayAccess}, {"node_" + mode, &g.NodeAccess}, {"way_oneway_" + mode, &g.OneWay},
		{"way_osm_id", &g.OSM},
		{"poly_lng", &g.Lng}, {"poly_lat", &g.Lat}, {"poly_node", &g.Nodes}, {"way_bbox", &g.Boxes},
		{"node_ways_data", &g.Ways}, {"node_in_way_data", &g.Positions}, {"way_node_point_data", &g.ShapeOffsets},
		{"poly_ptr", &g.PolyPtr}, {"node_ways_ptr", &g.NodePtr}, {"way_nodes_ptr", &g.WayPtr}, {"way_oneway_reverse", &g.Reverse},
	} {
		switch p := a.dst.(type) {
		case *[]float32:
			*p, err = array[float32](dir, a.name, "<f4")
		case *[]uint32:
			*p, err = array[uint32](dir, a.name, "<u4")
		case *[]int64:
			*p, err = array[int64](dir, a.name, "<i8")
		case *[]byte:
			*p, err = array[byte](dir, a.name, "|b1")
		}
		if err != nil {
			return nil, err
		}
	}
	nw, nn := len(g.PolyPtr)-1, len(g.NodePtr)-1
	if nw <= 0 || nn <= 0 || len(g.Boxes) != nw*4 || len(g.Reverse) != nw || len(g.WayPtr) != nw+1 ||
		len(g.Nodes) != len(g.Lng) || len(g.Lng) != len(g.Lat) || int(g.PolyPtr[nw]) != len(g.Lat) ||
		len(g.Ways) != len(g.Positions) || int(g.NodePtr[nn]) != len(g.Ways) || int(g.WayPtr[nw]) != len(g.ShapeOffsets) {
		return nil, errors.New("inconsistent py-osr arrays")
	}
	if len(g.OSM) != nw || len(g.WayAccess) != nw || len(g.NodeAccess) != nn || len(g.OneWay) != nw {
		return nil, errors.New("inconsistent access flags")
	}
	return &g, nil
}

// Index each accessible way in every tile touched by its bounding box. Use
// floor for both ends so candidates on tile boundaries are never lost.
type Grid map[cell][]uint32
type cell struct{ x, y int }

func tile(x float64) int { return int(math.Floor(x * 20)) }

func (g *Graph) IndexGrid(all bool) {
	g.Grid = make(Grid)
	for i, ok := range g.WayAccess {
		if !all && ok == 0 {
			continue
		}
		box := g.Boxes[4*i : 4*i+4]
		for x := tile(float64(box[0])); x <= tile(float64(box[2])); x++ {
			for y := tile(float64(box[1])); y <= tile(float64(box[3])); y++ {
				key := cell{x, y}
				g.Grid[key] = append(g.Grid[key], uint32(i))
			}
		}
	}
}

// Visit visits candidate ways in cell order. A way can occur in multiple
// cells. Zero disables the cell budget. Returning false stops the scan.
func (grid Grid) Visit(west, south, east, north float64, maxCells int, visit func(int) bool) bool {
	x0, x1, y0, y1 := tile(west), tile(east), tile(south), tile(north)
	if maxCells > 0 && (x1-x0+1)*(y1-y0+1) > maxCells {
		return false
	}
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for _, w := range grid[cell{x, y}] {
				if !visit(int(w)) {
					return false
				}
			}
		}
	}
	return true
}

// Occurrence translates a junction adjacency entry into a global shape index.
func (g *Graph) Occurrence(j int64) (w, k int) {
	w = int(g.Ways[j])
	k = int(g.PolyPtr[w]) + int(g.ShapeOffsets[g.WayPtr[w]+int64(g.Positions[j])])
	return w, k
}

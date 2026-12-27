package wayrouter

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// The extract is immutable for the lifetime of the server. Only touched pages
// of the national arrays need to be resident. The process owns these mappings.
func array[T byte | uint16 | uint32 | uint64 | int32 | int64 | float32](dir, name, dtype string) ([]T, error) {
	f, err := os.Open(filepath.Join(dir, name+".npy"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < 10 {
		return nil, fmt.Errorf("%s: truncated npy", name)
	}
	b, err := syscall.Mmap(int(f.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	var zero T
	width := int(unsafe.Sizeof(zero))
	offset := 10 + int(binary.LittleEndian.Uint16(b[8:10]))
	if string(b[:8]) != "\x93NUMPY\x01\x00" || offset > len(b) || offset%width != 0 || (len(b)-offset)%width != 0 ||
		!strings.Contains(string(b[10:offset]), "'descr': '"+dtype+"'") || !strings.Contains(string(b[10:offset]), "'fortran_order': False") {
		return nil, fmt.Errorf("%s: expected C-order NPY v1 %s", name, dtype)
	}
	if offset == len(b) {
		return []T{}, nil
	}
	return unsafe.Slice((*T)(unsafe.Pointer(&b[offset])), (len(b)-offset)/width), nil
}

type graph struct {
	lng, lat, boxes                []float32
	nodes, ways, positions, points []uint32
	polyPtr, nodePtr, wayPtr       []int64
	reverse, way, node, oneway     []byte
	nearby                         map[cell][]uint32
	osm                            []int64
	banned                         map[Turn]bool
	landmarks                      []landmark
}

func load(dir, mode string) (*graph, error) {
	g, err := loadRaw(dir, mode)
	if err == nil {
		g.indexWays()
	}
	return g, err
}

func loadRaw(dir, mode string) (*graph, error) {
	if mode != "bike" && mode != "car" {
		return nil, errors.New("invalid mode")
	}
	var err error
	// Stop loading after the first missing or incompatible array.
	var g graph
	for _, a := range []struct {
		name string
		dst  any
	}{
		{"way_" + mode, &g.way}, {"node_" + mode, &g.node}, {"way_oneway_" + mode, &g.oneway},
		{"way_osm_id", &g.osm},
		{"poly_lng", &g.lng}, {"poly_lat", &g.lat}, {"poly_node", &g.nodes}, {"way_bbox", &g.boxes},
		{"node_ways_data", &g.ways}, {"node_in_way_data", &g.positions}, {"way_node_point_data", &g.points},
		{"poly_ptr", &g.polyPtr}, {"node_ways_ptr", &g.nodePtr}, {"way_nodes_ptr", &g.wayPtr}, {"way_oneway_reverse", &g.reverse},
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
	nw, nn := len(g.polyPtr)-1, len(g.nodePtr)-1
	if nw <= 0 || nn <= 0 || len(g.boxes) != nw*4 || len(g.reverse) != nw || len(g.wayPtr) != nw+1 ||
		len(g.nodes) != len(g.lng) || len(g.lng) != len(g.lat) || int(g.polyPtr[nw]) != len(g.lat) ||
		len(g.ways) != len(g.positions) || int(g.nodePtr[nn]) != len(g.ways) || int(g.wayPtr[nw]) != len(g.points) {
		return nil, errors.New("inconsistent py-osr arrays")
	}
	if len(g.osm) != nw || len(g.way) != nw || len(g.node) != nn || len(g.oneway) != nw {
		return nil, errors.New("inconsistent access flags")
	}
	return &g, nil
}

// Point is a WGS84 longitude and latitude in degrees.
type Point [2]float64

const rad = math.Pi / 180
const meters = 6371008.8 * rad
const none = math.MaxUint32

func (g *graph) at(p int) Point { return Point{float64(g.lng[p]), float64(g.lat[p])} }
func (p Point) mix(q Point, t float64) Point {
	return Point{p[0] + (q[0]-p[0])*t, p[1] + (q[1]-p[1])*t}
}
func length(p, q Point) float64 {
	// Great-circle length of one consecutive pair of OSM shape points.
	a, b := math.Sin((q[1]-p[1])*rad/2), math.Sin((q[0]-p[0])*rad/2)
	return 2 * 6371008.8 * math.Asin(math.Min(1, math.Sqrt(a*a+b*b*math.Cos(p[1]*rad)*math.Cos(q[1]*rad))))
}

type match struct {
	way, seg  int
	p         Point
	offset, t float64
}

const snapRadius = 250.0

// Index each accessible way in every tile touched by its bounding box. Use
// floor for both ends so candidates on tile boundaries are never lost.
type cell struct{ x, y int }

func tile(x float64) int    { return int(math.Floor(x * 20)) }
func (g *graph) indexWays() { g.indexGrid(false) }
func (g *graph) indexGrid(all bool) {
	g.nearby = make(map[cell][]uint32)
	for i, ok := range g.way {
		if !all && ok == 0 {
			continue
		}
		box := g.boxes[4*i : 4*i+4]
		for x := tile(float64(box[0])); x <= tile(float64(box[2])); x++ {
			for y := tile(float64(box[1])); y <= tile(float64(box[3])); y++ {
				key := cell{x, y}
				g.nearby[key] = append(g.nearby[key], uint32(i))
			}
		}
	}
}

func (g *graph) snap(o Point) (match, bool) {
	best := match{way: -1, offset: snapRadius}
	g.projections(o, snapRadius, func(m match) {
		if m.offset < best.offset || m.offset == best.offset && m.way < best.way {
			best = m
		}
	})
	return best, best.way >= 0
}

// Report the closest accessible projection on each intersecting way.
// A way crossing several cells may be reported more than once.
func (g *graph) projections(o Point, radius float64, emit func(match)) {
	k := math.Cos(o[1] * rad)
	dx, dy := radius/(meters*k), radius/meters
	check := func(w int) {
		b := g.boxes[4*w : 4*w+4]
		if float64(b[0]) > o[0]+dx || float64(b[2]) < o[0]-dx || float64(b[1]) > o[1]+dy || float64(b[3]) < o[1]-dy || g.way[w] == 0 {
			return
		}
		best := match{way: -1, offset: radius}
		for j := int(g.polyPtr[w]); j+1 < int(g.polyPtr[w+1]); j++ {
			p, q := g.at(j), g.at(j+1)
			x, y := (q[0]-p[0])*k, q[1]-p[1]
			if x == 0 && y == 0 {
				continue
			}
			t := max(0., min(1., ((o[0]-p[0])*k*x+(o[1]-p[1])*y)/(x*x+y*y)))
			if (t == 0 && g.nodes[j] != none && g.node[g.nodes[j]] == 0) || (t == 1 && g.nodes[j+1] != none && g.node[g.nodes[j+1]] == 0) {
				continue
			}
			s := p.mix(q, t)
			if d := length(o, s); d < best.offset {
				best = match{w, j, s, d, t}
			}
		}
		if best.way >= 0 {
			emit(best)
		}
	}
	if g.nearby == nil {
		for w := range g.way {
			check(w)
		}
	} else {
		for x := tile(max(-180., o[0]-dx)); x <= tile(min(180., o[0]+dx)); x++ {
			for y := tile(o[1] - dy); y <= tile(o[1]+dy); y++ {
				for _, w := range g.nearby[cell{x, y}] {
					check(int(w))
				}
			}
		}
	}
}

// occurrence translates a junction adjacency entry into a global shape index.
func (g *graph) occurrence(j int64) (w, k int) {
	w = int(g.ways[j])
	k = int(g.polyPtr[w]) + int(g.points[g.wayPtr[w]+int64(g.positions[j])])
	return w, k
}

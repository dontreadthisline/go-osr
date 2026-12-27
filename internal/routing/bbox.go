package routing

import (
	"errors"
	"slices"
	"strings"
)

type Layer uint8

const (
	Roads Layer = iota
	Levels
	Platforms
)

var ErrTooLarge = errors.New("reduce bounding box")

// Bounds is an ordered, closed rectangle in WGS84 degrees.
type Bounds struct{ West, South, East, North float64 }

func (b Bounds) Valid() bool {
	return ValidPoint(Point{b.West, b.South}) && ValidPoint(Point{b.East, b.North}) && b.West <= b.East && b.South <= b.North
}

// Query returns descending floor numbers or the requested GeoJSON layer.
func (n *Network) Query(layer Layer, b Bounds, floor *float64) (any, error) {
	x, y, u, v := b.West, b.South, b.East, b.North
	car := n.modes["car"]
	seen := make(map[int]bool)
	var ways []int
	ok := car.Grid.Visit(x, y, u, v, 256, func(a int) bool {
		box := car.Boxes[4*a : 4*a+4]
		if !seen[a] && float64(box[0]) <= u && float64(box[1]) <= v && float64(box[2]) >= x && float64(box[3]) >= y {
			seen[a] = true
			ways = append(ways, a)
		}
		return len(ways) <= 100000
	})
	if !ok {
		return nil, ErrTooLarge
	}
	if layer == Levels {
		codes := map[byte]bool{}
		for _, a := range ways {
			codes[n.FromLevel[a]] = true
			codes[n.ToLevel[a]] = true
		}
		out := make([]float64, 0, len(codes))
		for code := range codes {
			out = append(out, level(code))
		}
		slices.Sort(out)
		slices.Reverse(out)
		return out, nil
	}
	fc := Collection{Type: "FeatureCollection", Features: []feature{}}
	// Bound both feature overhead and the size of full way geometries.
	left := 100000
	shape := func(a int) []Point {
		pts := make([]Point, 0, car.PolyPtr[a+1]-car.PolyPtr[a])
		for i := int(car.PolyPtr[a]); i < int(car.PolyPtr[a+1]); i++ {
			pts = append(pts, car.at(i))
		}
		return pts
	}
	if layer == Platforms {
		for i, ref := range n.PlatformRefs {
			if floor != nil && n.PlatformLevels[i] != levelCode(*floor) {
				continue
			}
			var geom geometry
			kind := "node"
			if n.PlatformKinds[i] == 0 {
				p := Point{float64(n.NodeLng[ref]), float64(n.NodeLat[ref])}
				if p[0] < x || p[0] > u || p[1] < y || p[1] > v {
					continue
				}
				geom = geometry{"Point", p}
			} else {
				if !seen[int(ref)] {
					continue
				}
				kind = "way"
				left -= int(car.PolyPtr[ref+1] - car.PolyPtr[ref])
				if left < 0 {
					return nil, ErrTooLarge
				}
				geom = geometry{"LineString", shape(int(ref))}
			}
			if len(fc.Features) >= 10000 {
				return nil, ErrTooLarge
			}
			props := map[string]any{"type": kind, "platform_idx": i, "level": level(n.PlatformLevels[i]), "names": strings.Join(n.PlatformNames[i], "\n")}
			fc.Features = append(fc.Features, feature{"Feature", props, geom})
		}
	} else {
		slices.Sort(ways)
		for _, a := range ways {
			left -= int(car.PolyPtr[a+1] - car.PolyPtr[a])
			if left < 0 || len(fc.Features)+1+int(n.DistPtr[a+1]-n.DistPtr[a]) > 10000 {
				return nil, ErrTooLarge
			}
			pts := shape(a)
			for j, dist := range n.Distances[n.DistPtr[a]:n.DistPtr[a+1]] {
				k := int(car.WayPtr[a]) + j
				props := n.graphProps(a, "edge")
				props["distance"] = dist
				u, v := n.WayNodes[k], n.WayNodes[k+1]
				fc.Features = append(fc.Features, line(props, []Point{
					{float64(n.NodeLng[u]), float64(n.NodeLat[u])},
					{float64(n.NodeLng[v]), float64(n.NodeLat[v])},
				}))
			}
			fc.Features = append(fc.Features, line(n.graphProps(a, "geometry"), pts))
		}
	}
	return fc, nil
}

func (n *Network) graphProps(w int, kind string) map[string]any {
	car, bike := n.modes["car"], n.modes["bike"]
	return map[string]any{
		"type": kind, "osm_way_id": car.OSM[w], "internal_id": w, "component": n.Component[w], "name": n.Name(w),
		"car": car.WayAccess[w] != 0, "bike": bike.WayAccess[w] != 0, "foot": n.FootAccess[w] != 0,
		"oneway_car": car.OneWay[w] != 0, "oneway_bike": bike.OneWay[w] != 0, "oneway_reverse": car.Reverse[w] != 0,
		"max_speed": n.SpeedKMH[w], "from_level": level(n.FromLevel[w]), "to_level": level(n.ToLevel[w]), "is_elevator": n.Elevator[w] != 0,
		"sidewalk_separate": n.Sidewalk[w] != 0, "is_steps": n.Steps[w] != 0, "is_parking": n.Platform[w] != 0, "is_ramp": n.Ramp[w] != 0,
	}
}

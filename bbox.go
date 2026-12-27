package wayrouter

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

func (n *network) bbox(w http.ResponseWriter, path string, body []byte) {
	var req struct {
		Waypoints []*float64 `json:"waypoints"`
		Level     *float64   `json:"level"`
		Profile   string     `json:"profile"`
	}
	if json.Unmarshal(body, &req) != nil || len(req.Waypoints) != 4 || slices.Contains(req.Waypoints, nil) {
		invalid(w, "expected four waypoints")
		return
	}
	b := req.Waypoints
	x, y, u, v := *b[0], *b[1], *b[2], *b[3]
	if !(Point{x, y}).valid() || !(Point{u, v}).valid() || x > u || y > v {
		invalid(w, "invalid bounding box")
		return
	}
	tooLarge := func() { problem(w, 413, "reduce bounding box") }
	if (tile(u)-tile(x)+1)*(tile(v)-tile(y)+1) > 256 {
		tooLarge()
		return
	}
	car := n.modes["car"]
	seen := make(map[int]bool)
	var ways []int
	for i := tile(x); i <= tile(u); i++ {
		for j := tile(y); j <= tile(v); j++ {
			for _, id := range car.nearby[cell{i, j}] {
				a := int(id)
				box := car.boxes[4*a : 4*a+4]
				if !seen[a] && float64(box[0]) <= u && float64(box[1]) <= v && float64(box[2]) >= x && float64(box[3]) >= y {
					seen[a] = true
					ways = append(ways, a)
					if len(ways) > 100000 {
						tooLarge()
						return
					}
				}
			}
		}
	}
	if path == "/api/levels" {
		codes := map[byte]bool{}
		for _, a := range ways {
			codes[n.from[a]] = true
			codes[n.to[a]] = true
		}
		out := make([]float64, 0, len(codes))
		for code := range codes {
			out = append(out, level(code))
		}
		slices.Sort(out)
		slices.Reverse(out)
		respond(w, 200, out)
		return
	}
	fc := collection{Type: "FeatureCollection", Features: []feature{}}
	// Bound both feature overhead and the size of full way geometries.
	left := 100000
	shape := func(a int) []Point {
		pts := make([]Point, 0, car.polyPtr[a+1]-car.polyPtr[a])
		for i := int(car.polyPtr[a]); i < int(car.polyPtr[a+1]); i++ {
			pts = append(pts, car.at(i))
		}
		return pts
	}
	if path == "/api/platforms" {
		for i, ref := range n.refs {
			if req.Level != nil && n.levels[i] != levelCode(*req.Level) {
				continue
			}
			var geom geometry
			kind := "node"
			if n.kinds[i] == 0 {
				p := Point{float64(n.nodeLng[ref]), float64(n.nodeLat[ref])}
				if p[0] < x || p[0] > u || p[1] < y || p[1] > v {
					continue
				}
				geom = geometry{"Point", p}
			} else {
				if !seen[int(ref)] {
					continue
				}
				kind = "way"
				left -= int(car.polyPtr[ref+1] - car.polyPtr[ref])
				if left < 0 {
					tooLarge()
					return
				}
				geom = geometry{"LineString", shape(int(ref))}
			}
			if len(fc.Features) >= 10000 {
				tooLarge()
				return
			}
			props := map[string]any{"type": kind, "platform_idx": i, "level": level(n.levels[i]), "names": strings.Join(n.platformNames[i], "\n")}
			fc.Features = append(fc.Features, feature{"Feature", props, geom})
		}
	} else {
		slices.Sort(ways)
		for _, a := range ways {
			left -= int(car.polyPtr[a+1] - car.polyPtr[a])
			if left < 0 || len(fc.Features)+1+int(n.distPtr[a+1]-n.distPtr[a]) > 10000 {
				tooLarge()
				return
			}
			pts := shape(a)
			for j, dist := range n.distances[n.distPtr[a]:n.distPtr[a+1]] {
				k := int(car.wayPtr[a]) + j
				props := n.graphProps(a, "edge")
				props["distance"] = dist
				u, v := n.wayNodes[k], n.wayNodes[k+1]
				fc.Features = append(fc.Features, line(props, []Point{
					{float64(n.nodeLng[u]), float64(n.nodeLat[u])},
					{float64(n.nodeLng[v]), float64(n.nodeLat[v])},
				}))
			}
			fc.Features = append(fc.Features, line(n.graphProps(a, "geometry"), pts))
		}
	}
	respond(w, 200, fc)
}
func (n *network) graphProps(w int, kind string) map[string]any {
	car, bike := n.modes["car"], n.modes["bike"]
	return map[string]any{
		"type": kind, "osm_way_id": car.osm[w], "internal_id": w, "component": n.component[w], "name": n.name(w),
		"car": car.way[w] != 0, "bike": bike.way[w] != 0, "foot": n.foot[w] != 0,
		"oneway_car": car.oneway[w] != 0, "oneway_bike": bike.oneway[w] != 0, "oneway_reverse": car.reverse[w] != 0,
		"max_speed": n.speed[w], "from_level": level(n.from[w]), "to_level": level(n.to[w]), "is_elevator": n.elevator[w] != 0,
		"sidewalk_separate": n.sidewalk[w] != 0, "is_steps": n.steps[w] != 0, "is_parking": n.platform[w] != 0, "is_ramp": n.ramp[w] != 0,
	}
}

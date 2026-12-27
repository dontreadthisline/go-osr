package wayrouter

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"unsafe"
)

type navTags struct {
	Highway     string `json:"highway"`
	Ref         string `json:"ref"`
	Destination string `json:"destination"`
	Forward     string `json:"forward"`
	Backward    string `json:"backward"`
	Roundabout  bool   `json:"roundabout"`
}
type navData struct {
	Version  int       `json:"version"`
	WayHash  string    `json:"way_sha256"`
	CodeHash string    `json:"code_sha256"`
	Rows     []navTags `json:"rows"`
	codes    []uint32
}

func columnHash[T int64 | uint32](xs []T) string {
	var item T
	b := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(xs))), len(xs)*int(unsafe.Sizeof(item)))
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (n *network) loadNavigation(dir string) error {
	buf, err := os.ReadFile(filepath.Join(dir, "nav.json"))
	if err != nil {
		return err
	}
	var nav navData
	if err = json.Unmarshal(buf, &nav); err != nil {
		return err
	}
	ids := n.modes["car"].osm
	if err = loadColumn(dir, "nav_code", "<u4", len(ids), &nav.codes); err != nil {
		return err
	}
	if nav.Version != 1 || columnHash(ids) != nav.WayHash || columnHash(nav.codes) != nav.CodeHash {
		return fmt.Errorf("navigation sidecar version or digest mismatch")
	}
	for i, c := range nav.codes {
		if int(c) >= len(nav.Rows) {
			return fmt.Errorf("navigation row out of range at way %d", i)
		}
	}
	n.nav = &nav
	return nil
}

type branch struct {
	WayID       int64   `json:"way_id"`
	Name        string  `json:"name"`
	Highway     string  `json:"highway"`
	Ref         string  `json:"ref"`
	Destination string  `json:"destination"`
	Roundabout  bool    `json:"roundabout"`
	Heading     float64 `json:"heading"`
}

type navigation struct {
	Profile string `json:"profile"`
	branch
	EndHeading   float64  `json:"end_heading"`
	Node         int      `json:"node"`
	Alternatives []branch `json:"alternatives"`
}

func (t *routeSearch) road(w, d int, heading float64) branch {
	b := branch{WayID: t.g.osm[w], Name: t.name(w), Heading: heading}
	if t.nav != nil {
		row := t.nav.Rows[t.nav.codes[w]]
		b.Highway, b.Ref, b.Destination, b.Roundabout = row.Highway, row.Ref, row.Destination, row.Roundabout
		if d > 0 && row.Forward != "" {
			b.Destination = row.Forward
		}
		if d < 0 && row.Backward != "" {
			b.Destination = row.Backward
		}
	}
	return b
}

func azimuth(p, q Point) float64 {
	x := math.Remainder(q[0]-p[0], 360) * math.Cos((p[1]+q[1])*rad/2)
	y := q[1] - p[1]
	return math.Mod(math.Round((math.Atan2(x, y)/rad+360)*100)/100, 360)
}

// Read from one endpoint until the bearing spans at least 12 m or we run
// out of shape points. end=true returns the incoming heading, in travel order.
func shapeHeading(pts []Point, end bool) float64 {
	if len(pts) < 2 {
		return 0
	}
	i, d := 0, 1
	if end {
		i, d = len(pts)-1, -1
	}
	p, q := pts[i], pts[i]
	for j := i + d; j >= 0 && j < len(pts); j += d {
		if length(p, pts[j]) < 0.1 {
			continue
		}
		q = pts[j]
		if length(p, q) >= 12 {
			break
		}
	}
	if end {
		return azimuth(q, p)
	}
	return azimuth(p, q)
}

// Absolute polyline indices distinguish two occurrences of the same way
// at a self-intersection. d points OUT of this node, including for the
// approach (where it is the reverse of the direction just travelled).
type arm struct{ at, d int }

func (t *routeSearch) alternatives(node uint32, floor byte, outgoing, back arm) []branch {
	g := t.g
	out := []branch{}
	for j := g.nodePtr[node]; j < g.nodePtr[node+1]; j++ {
		w := int(g.ways[j])
		a := g.wayPtr[w] + int64(g.positions[j])
		i := int(g.polyPtr[w]) + int(g.points[a])
		for _, d := range []int{-1, 1} {
			b := a + int64(d)
			if b < g.wayPtr[w] || b >= g.wayPtr[w+1] || !g.allowed(w, d) || (arm{i, d}) == outgoing || (arm{i, d}) == back {
				continue
			}
			dst := t.wayNodes[b]
			if g.node[dst] == 0 || t.nextLevels(dst, w, floor, true) == 0 {
				continue
			}
			end := int(g.polyPtr[w]) + int(g.points[b])
			p, q := g.at(i), g.at(i)
			for k := i; k != end; {
				k += d
				next := g.at(k)
				dist := length(p, next)
				if dist < .1 {
					continue
				}
				q = next
				if dist >= 12 {
					break
				}
			}
			if p != q {
				out = append(out, t.road(w, d, azimuth(p, q)))
			}
		}
	}
	return out
}

func (t *routeSearch) navFor(w int, outgoing, back arm, floor byte, pts []Point) navigation {
	nav := navigation{Profile: t.profile, branch: t.road(w, outgoing.d, shapeHeading(pts, false)), EndHeading: shapeHeading(pts, true), Node: -1, Alternatives: []branch{}}
	if outgoing.at >= 0 {
		node := t.g.nodes[outgoing.at]
		nav.Node = int(node)
		nav.Alternatives = t.alternatives(node, floor, outgoing, back)
	}
	return nav
}

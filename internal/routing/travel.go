package routing

import (
	"container/heap"
	"context"
	"math"
	"math/bits"
	"slices"
	"sort"
)

type routeSearch struct {
	*Network
	g                  *graph
	profile            string
	speed              float64
	uturn              bool
	maxCost, remaining int
}

type price struct{ cost, duration int }

func seconds(dist, speed float64) int {
	if dist == 0 || speed <= 0 {
		return 0
	}
	// Values beyond the API's maximum budget need never enter the heap.
	return int(min(100001., math.RoundToEven(dist/speed)))
}

func (t *routeSearch) price(w, distance int) price {
	dist := float64(distance)
	switch t.profile {
	case "car":
		base := seconds(dist*3.6, float64(t.SpeedKMH[w]))
		cost := base
		if t.Destination[w] != 0 {
			cost = base*5 + 120
		}
		return price{cost, base}
	case "bike":
		speed := 4.2
		if t.BigStreet[w] != 0 {
			speed -= .7
		}
		if t.MotorVehicleNo[w] != 0 {
			speed += .5
		}
		return price{seconds(dist, speed), seconds(dist, 4.2)}
	default:
		speed := t.speed
		if t.BigStreet[w] != 0 {
			speed -= .2
		}
		if t.MotorVehicleNo[w] != 0 {
			speed += .1
		}
		p := price{seconds(dist, speed), seconds(dist, t.speed)}
		if t.FootAccess[w] == 0 {
			p.cost += 90
		}
		if t.Sidewalk[w] != 0 {
			p.cost += 45
		}
		return p
	}
}

type metadata struct {
	Distance float64 `json:"distance"`
	Duration int     `json:"duration"`
}
type segment struct {
	Level    float64 `json:"level"`
	ID       int64   `json:"osm_way_id"`
	Name     string  `json:"name"`
	Cost     int     `json:"cost"`
	Distance int     `json:"distance"`
}
type geometry struct {
	Type        string `json:"type"`
	Coordinates any    `json:"coordinates"`
}
type feature struct {
	Type       string   `json:"type"`
	Properties any      `json:"properties"`
	Geometry   geometry `json:"geometry"`
}
type Collection struct {
	Type     string    `json:"type"`
	Metadata *metadata `json:"metadata,omitempty"`
	Features []feature `json:"features"`
}

func line(props any, points []Point) feature {
	return feature{"Feature", props, geometry{"LineString", points}}
}

type annotatedSegment struct {
	segment
	Nav navigation `json:"nav"`
}

func (fc *Collection) add(s segment, duration int, pts []Point, nav navigation) {
	fc.Features = append(fc.Features, line(annotatedSegment{s, nav}, pts))
	fc.Metadata.Distance += float64(s.Distance)
	fc.Metadata.Duration += duration
}

// The two access legs include the offset from the query to its projection
// plus the polyline up to the first routable node. Price each as one way.
type accessLeg struct {
	m              match
	at             int
	distance, cost int
}
type candidate struct {
	way    int
	offset float64
	links  []accessLeg
}

func (t *routeSearch) matches(loc Location, sign int) []candidate {
	g := t.g
	var out []candidate
	for radius := 100.; radius <= 1600 && len(out) == 0; radius *= 2 {
		seen := make(map[int]bool)
		g.projections(loc.Point, radius, func(m match) {
			w := m.way
			if seen[w] {
				return
			}
			seen[w] = true
			// Same equirectangular offset as the Python matcher.
			m.offset = math.Hypot((m.p[0]-loc.Point[0])*111320*math.Cos(loc.Point[1]*rad), (m.p[1]-loc.Point[1])*110574)
			if m.offset > radius {
				return
			}
			c := candidate{way: w, offset: m.offset}
			for _, d := range []int{-1, 1} {
				if !g.allowed(w, d*sign) {
					continue
				}
				i := m.seg
				if d > 0 {
					i++
				}
				dist, p := m.offset, m.p
				for ; i >= int(g.PolyPtr[w]) && i < int(g.PolyPtr[w+1]); i += d {
					q := g.at(i)
					dist += apiLength(p, q)
					p = q
					n := g.Nodes[i]
					if n == none {
						continue
					}
					if g.NodeAccess[n] == 0 {
						break
					}
					if t.pedestrian() && loc.Level != nil {
						code := levelCode(*loc.Level)
						if t.FromLevel[w] != code && t.ToLevel[w] != code && !(code == 33 && t.FromLevel[w] == 0 && t.ToLevel[w] == 0) && !covers(t.elevatorLevels(n), code) {
							break
						}
					}
					meters := int(math.RoundToEven(dist))
					c.links = append(c.links, accessLeg{m, i, meters, t.price(w, meters).cost})
					break
				}
			}
			if len(c.links) > 0 {
				out = append(out, c)
			}
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].offset == out[j].offset {
			return out[i].way < out[j].way
		}
		return out[i].offset < out[j].offset
	})
	return out
}

func apiLength(p, q Point) float64 { return Distance(p, q) * (6371000. / 6371008.8) }

type state struct {
	node  uint32
	floor byte
	// Signed, one-based way-node entry. Only car with uturn enabled
	// needs to distinguish arrivals at the same junction.
	arrival int64
}

type step struct {
	state
	prev     *step
	total    int
	way      int
	from, to int64 // offsets in way_nodes_data, or index of the initial access leg
	price    price
}
type steps []*step

func (q steps) Len() int           { return len(q) }
func (q steps) Less(i, j int) bool { return q[i].total < q[j].total }
func (q steps) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *steps) Push(v any)        { *q = append(*q, v.(*step)) }
func (q *steps) Pop() any {
	a := *q
	i := len(a) - 1
	v := a[i]
	a[i] = nil
	*q = a[:i]
	return v
}

type target struct {
	rank int
	link accessLeg
}

// Once a fallback destination is reachable, bound the extra work spent
// looking for a closer match. Use the profile bounds from py-osr.
func (t *routeSearch) fallbackBound(cost int, beeline float64) int {
	speed := t.speed - .2
	switch t.profile {
	case "car":
		speed = 15. / 3.6
	case "bike":
		speed = 3.5
	}
	if speed <= 0 {
		return t.maxCost
	}
	c := float64(cost)
	return 1 + int(min(float64(t.maxCost), 2*c+min(beeline, 1000.)/speed, c+10000/speed))
}

// Multi-source Dijkstra for both sides of an origin way. Prefer the
// nearest reachable destination way, then its cheapest feasible side.
func (t *routeSearch) shortest(ctx context.Context, origin candidate, goals []candidate, end Location, beeline float64) (*step, accessLeg, error) {
	g := t.g
	targets := make(map[uint32][]target)
	first := len(goals)
	for rank, c := range goals {
		if t.Component[origin.way] != t.Component[c.way] {
			continue
		}
		for _, l := range c.links {
			if l.cost >= t.maxCost {
				continue
			}
			n := g.Nodes[l.at]
			targets[n] = append(targets[n], target{rank, l})
			first = min(first, rank)
		}
	}
	if len(targets) == 0 {
		return nil, accessLeg{}, ErrUnreachable
	}
	q := steps{}
	best := make(map[state]int)
	bound := t.maxCost
	push := func(s step) {
		if s.total >= bound {
			return
		}
		if old, ok := best[s.state]; ok && s.total >= old {
			return
		}
		best[s.state] = s.total
		heap.Push(&q, &s)
	}
	for i, l := range origin.links {
		st := state{node: g.Nodes[l.at]}
		if t.pedestrian() {
			st.floor = t.FromLevel[origin.way]
		}
		push(step{state: st, from: int64(i), total: l.cost})
	}
	var finish *step
	var last accessLeg
	rank, total := len(goals), t.maxCost
	for len(q) > 0 && q[0].total < bound {
		if err := ctx.Err(); err != nil {
			return nil, last, err
		}
		x := heap.Pop(&q).(*step)
		if x.total != best[x.state] {
			continue
		}
		if t.remaining == 0 {
			return nil, last, ErrLimit
		}
		t.remaining--
		for _, dest := range targets[x.node] {
			l := dest.link
			if t.pedestrian() && end.Level != nil && x.floor != 0 && x.floor != levelCode(*end.Level) {
				continue
			}
			if t.nextLevels(x.node, l.m.way, x.floor, false) == 0 {
				continue
			}
			sum := x.total + l.cost
			if sum >= t.maxCost || dest.rank > rank || dest.rank == rank && sum >= total {
				continue
			}
			finish, last, rank, total = x, l, dest.rank, sum
			if rank == first {
				bound = min(bound, total)
			} else {
				bound = min(bound, t.fallbackBound(x.total, beeline))
			}
		}
		for j := g.NodePtr[x.node]; j < g.NodePtr[x.node+1]; j++ {
			w := int(g.Ways[j])
			a := g.WayPtr[w] + int64(g.Positions[j])
			for _, d := range []int64{-1, 1} {
				b := a + d
				if b < g.WayPtr[w] || b >= g.WayPtr[w+1] || !g.allowed(w, int(d)) {
					continue
				}
				n := t.WayNodes[b]
				if g.NodeAccess[n] == 0 {
					continue
				}
				p := t.price(w, t.distance(w, a, b))
				st := state{node: n}
				if t.profile == "car" && t.uturn {
					if x.arrival == -d*(a+1) {
						p.cost += 120
					}
					st.arrival = d * (b + 1)
				}
				if t.pedestrian() && t.NodeElevator[n] != 0 {
					p.cost += 90
					p.duration += 90
				}
				for levels := t.nextLevels(n, w, x.floor, true); levels != 0; levels &= levels - 1 {
					st.floor = byte(bits.TrailingZeros64(levels))
					push(step{st, x, x.total + p.cost, w, a, b, p})
				}
			}
		}
	}
	if finish == nil {
		return nil, last, ErrUnreachable
	}
	return finish, last, nil
}

func (t *routeSearch) distance(w int, a, b int64) int {
	return int(t.Distances[t.DistPtr[w]+min(a, b)-t.g.WayPtr[w]])
}

func (t *routeSearch) addLink(fc *Collection, l accessLeg, loc Location, reverse bool, back arm, floor byte) arm {
	pts := []Point{loc.Point, l.m.p}
	i, d := l.m.seg+1, 1
	if l.at <= l.m.seg {
		i, d = l.m.seg, -1
	}
	for ; ; i += d {
		p := t.g.at(i)
		if p != pts[len(pts)-1] {
			pts = append(pts, p)
		}
		if i == l.at {
			break
		}
	}
	if reverse {
		slices.Reverse(pts)
	}
	// Discard the projected-to-input connector when measuring headings.
	side := arm{l.at, -d}
	out, shape := arm{-1, d}, pts[1:]
	if reverse {
		out, shape = side, pts[:len(pts)-1]
	}
	nav := t.navFor(l.m.way, out, back, floor, shape)
	if len(shape) < 2 || len(shape) == 2 && Distance(shape[0], shape[1]) < 0.1 {
		nav.branch = branch{}
		nav.EndHeading = 0
		side = arm{}
	}
	fc.add(segment{Level: loc.level(), Cost: l.cost, Distance: l.distance}, l.cost, pts, nav)
	if len(shape) < 2 {
		return arm{}
	}
	return side
}

func (t *routeSearch) route(ctx context.Context, start, end Location) (Collection, error) {
	fc := Collection{Type: "FeatureCollection", Metadata: &metadata{}}
	d := apiLength(start.Point, end.Point)
	if d < 8 {
		fc.add(segment{Level: start.level(), Cost: 60, Distance: int(d)}, 60, []Point{start.Point, end.Point}, navigation{Profile: t.profile, Node: -1, Alternatives: []branch{}, branch: branch{Heading: azimuth(start.Point, end.Point)}, EndHeading: azimuth(start.Point, end.Point)})
		fc.Metadata.Distance = d
		return fc, nil
	}
	origins, goals := t.matches(start, 1), t.matches(end, -1)
	if len(origins) == 0 || len(goals) == 0 {
		return fc, ErrSnap
	}
	for i, c := range goals {
		if i > 5 && c.offset > d/3 {
			goals = goals[:i]
			break
		}
	}
	for _, origin := range origins {
		if err := ctx.Err(); err != nil {
			return fc, err
		}
		x, last, err := t.shortest(ctx, origin, goals, end, d)
		if err == ErrUnreachable {
			continue
		}
		if err != nil {
			return fc, err
		}
		var path []*step
		for ; x.prev != nil; x = x.prev {
			path = append(path, x)
		}
		slices.Reverse(path)
		back := t.addLink(&fc, origin.links[x.from], start, false, arm{}, x.floor)
		currentFloor := x.floor
		r := Router{t.g}
		for _, s := range path {
			w := s.way
			pos := func(i int64) float64 { return float64(t.g.PolyPtr[w] + int64(t.g.ShapeOffsets[i])) }
			id, points, err := r.Shape(Leg{Way: w, From: pos(s.from), To: pos(s.to)})
			if err != nil {
				return fc, err
			}
			code := t.FromLevel[w]
			if s.from > s.to {
				code = t.ToLevel[w]
			}
			fc.add(segment{level(code), id, t.Name(w), s.price.cost, t.distance(w, s.from, s.to)}, s.price.duration, points, t.navFor(w, arm{int(pos(s.from)), int(s.to - s.from)}, back, currentFloor, points))
			back = arm{int(pos(s.to)), int(s.from - s.to)}
			currentFloor = s.floor
		}
		t.addLink(&fc, last, end, true, back, currentFloor)
		return fc, nil
	}
	return fc, ErrUnreachable
}

// Location distinguishes an unspecified floor from an explicit ground floor.
type Location struct {
	Point Point
	Level *float64
}

func (loc Location) level() float64 {
	if loc.Level == nil {
		return 0
	}
	return level(levelCode(*loc.Level))
}

type TravelOptions struct {
	Profile             string
	FootSpeed           float64
	Uturn               bool
	MaxCost, Expansions int
}

func (n *Network) Supports(profile string) bool { return n.modes[profile] != nil }

// Travel allocates a single expansion budget across all endpoint candidates.
func (n *Network) Travel(ctx context.Context, start, end Location, opt TravelOptions) (Collection, error) {
	t := routeSearch{Network: n, g: n.modes[opt.Profile], profile: opt.Profile, speed: opt.FootSpeed, uturn: opt.Uturn, maxCost: opt.MaxCost, remaining: opt.Expansions}
	return t.route(ctx, start, end)
}

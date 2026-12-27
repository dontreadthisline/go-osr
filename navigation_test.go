package wayrouter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func readNav(t *testing.T, h http.Handler, q string) []navigation {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/route", strings.NewReader(q)))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var fc struct {
		Features []struct{ Properties annotatedSegment }
	}
	check(t, json.Unmarshal(w.Body.Bytes(), &fc))
	var result []navigation
	for _, f := range fc.Features {
		n := f.Properties.Nav
		if n.Profile != "car" || n.Alternatives == nil {
			t.Fatalf("missing navigation on %+v", f.Properties)
		}
		result = append(result, n)
	}
	if len(result) == 0 || result[0].Node != -1 {
		t.Fatal(result)
	}
	return result
}

func TestNavigation(t *testing.T) {
	s := testAPI()
	s.net.nav = &navData{codes: []uint32{0, 1, 0}, Rows: []navTags{{}, {Highway: "trunk_link", Ref: "G1", Forward: "东", Backward: "西"}}}
	ns := readNav(t, s, testCar)
	if len(ns) != 3 || ns[0].WayID != 11 || ns[2].WayID != 33 || ns[2].Node != 2 {
		t.Fatal(ns)
	}
	n := ns[1]
	if n.Node != 1 || n.WayID != 22 || n.Name != "弯路" || n.Highway != "trunk_link" || n.Ref != "G1" || n.Destination != "东" || n.Heading != 45 || n.EndHeading != 135 {
		t.Fatal(n)
	}
	for _, n := range ns {
		if len(n.Alternatives) != 0 {
			t.Fatal(n)
		}
	}
	short := readNav(t, s, strings.Replace(testCar, "0.0055", "0.00051", 1))
	if len(short) != 1 || short[0].WayID != 0 {
		t.Fatal(short)
	}
}

func TestAlternativeArms(t *testing.T) {
	s := testAPI()
	s.net.nav = &navData{codes: []uint32{0, 1, 0}, Rows: []navTags{{}, {Forward: "东", Backward: "西"}}}
	r := routeSearch{network: s.net, profile: "car", g: s.net.modes["car"]}
	// Approach from a different road with no excluded return arm.
	a := r.alternatives(1, 0, arm{2, 1}, arm{})
	if len(a) != 1 || a[0].WayID != 11 || a[0].Heading != 270 {
		t.Fatal(a)
	}
	r.g.node[0] = 0
	if a := r.alternatives(1, 0, arm{2, 1}, arm{}); len(a) != 0 {
		t.Fatal(a)
	}
	if a := r.alternatives(2, 0, arm{5, 1}, arm{}); len(a) != 0 {
		t.Fatal("against traffic", a)
	}
	r.profile, r.g = "foot", s.net.modes["foot"]
	a = r.alternatives(2, 0, arm{5, 1}, arm{})
	if len(a) != 1 || a[0].Destination != "西" || a[0].Heading != 315 {
		t.Fatal(a)
	}
	r.from[1] = 36
	if a := r.alternatives(2, 34, arm{5, 1}, arm{}); len(a) != 0 {
		t.Fatal("wrong level", a)
	}
}

func TestBeijingNavigation(t *testing.T) {
	dir, nav := os.Getenv("OSR_DATA"), os.Getenv("OSR_NAV")
	if dir == "" || nav == "" {
		t.Skip("set OSR_DATA and OSR_NAV for Beijing")
	}
	h, err := OpenAPIWithNavigation(dir, nav, 1, 40000)
	check(t, err)
	for _, tc := range []struct {
		name, query string
		match       func(navigation) bool
	}{
		{"ring", `{"profile":"car","uturn":false,"max":86400,"start":{"lng":116.4311142,"lat":39.9085842},"destination":{"lng":116.4282858,"lat":39.9057558}}`, func(n navigation) bool { return n.Roundabout }},
		{"ramp", `{"profile":"car","uturn":false,"max":86400,"start":{"lng":116.4277900,"lat":39.9309400},"destination":{"lng":116.4297900,"lat":39.9289400}}`, func(n navigation) bool { return n.Highway == "trunk_link" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ns := readNav(t, h, tc.query)
			for i, n := range ns {
				if i > 0 && i < len(ns)-1 && n.Node >= 0 && n.WayID > 0 && tc.match(n) {
					return
				}
			}
			t.Fatal(ns)
		})
	}
}

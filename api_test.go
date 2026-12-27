package wayrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Three ways, four junctions, and a shape point on the middle way.
// The endpoints snap only to the outer ways within the first 100 m.
func testAPI() *service {
	g := &graph{
		lng:     []float32{0, .002, .002, .003, .004, .004, .006},
		lat:     []float32{0, 0, 0, .001, 0, 0, 0},
		nodes:   []uint32{0, 1, 1, none, 2, 2, 3},
		polyPtr: []int64{0, 2, 5, 7}, wayPtr: []int64{0, 2, 4, 6},
		nodePtr: []int64{0, 1, 3, 5, 6},
		points:  []uint32{0, 1, 0, 2, 0, 1},
		ways:    []uint32{0, 0, 1, 1, 2, 2}, positions: []uint32{0, 1, 0, 1, 0, 1},
		boxes: []float32{0, 0, .002, 0, .002, 0, .004, .001, .004, 0, .006, 0},
		way:   []byte{1, 1, 1}, node: []byte{1, 1, 1, 1},
		oneway: []byte{0, 1, 0}, reverse: make([]byte, 3), osm: []int64{11, 22, 33},
	}
	g.indexGrid(true)
	f := *g
	f.oneway = make([]byte, 3)
	n := &network{
		modes: map[string]*graph{"car": g, "bike": g, "foot": &f, "wheelchair": &f},
		names: []string{"弯路"}, nameIndex: []int32{-1, 0, -1}, foot: f.way,
		big: make([]byte, 3), quiet: make([]byte, 3), sidewalk: make([]byte, 3),
		destination: make([]byte, 3), steps: make([]byte, 3), elevator: make([]byte, 3),
		ramp: make([]byte, 3), from: make([]byte, 3), to: make([]byte, 3),
		nodeElevator: make([]byte, 4), speed: []uint16{36, 36, 36},
		component: make([]uint32, 3), wayNodes: []uint32{0, 1, 1, 2, 2, 3},
		distances: []uint32{222, 315, 222}, distPtr: []int64{0, 1, 2, 3},
	}
	return &service{n, make(chan struct{}, 2), 100}
}

const testPair = `"start":{"lat":0,"lng":0.0005},"destination":{"lat":0,"lng":0.0055}`
const testCar = `{` + testPair + `,"profile":"car","uturn":false}`

func apiCall(s *service, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestAPIRestrictions(t *testing.T) {
	s := testAPI()
	call := func(body string, status int) string {
		t.Helper()
		w := apiCall(s, "POST", "/api/route", body)
		if w.Code != status {
			t.Fatalf("%s: got %d %s", body, w.Code, w.Body)
		}
		return w.Body.String()
	}
	body := call(testCar, 200)
	var fc struct {
		Metadata metadata
		Features []struct {
			Properties segment
			Geometry   struct{ Coordinates []Point }
		}
	}
	if json.Unmarshal([]byte(body), &fc) != nil || len(fc.Features) != 3 || fc.Metadata != (metadata{649, 66}) {
		t.Fatal(body)
	}
	mid := fc.Features[1]
	if mid.Properties != (segment{0, 22, "弯路", 32, 315}) || len(mid.Geometry.Coordinates) != 3 || mid.Geometry.Coordinates[1][1] == 0 {
		t.Fatal(mid)
	}
	call(`{`+testPair+`,"profile":"car","max":66}`, 404)
	call(`{`+testPair+`,"profile":"car","max":67}`, 200)
	backward := `{` + testPair + `,"profile":"bike","direction":"backward"}`
	call(backward, 404)
	call(`{`+testPair+`,"direction":"backward"}`, 200)
	g := s.net.modes["car"]
	g.reverse[1] = 1
	call(testCar, 404)
	call(backward, 200)
	g.reverse[1] = 0
	g.way[1] = 0
	call(testCar, 404)
	g.way[1] = 1
	g.node[2] = 0
	call(testCar, 404)
	g.node[2] = 1
	s.net.destination[1] = 1
	call(`{`+testPair+`,"profile":"car","max":200}`, 404)
	call(testCar, 200)
}

func TestAPIValidation(t *testing.T) {
	s := testAPI()
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/health", "", 200}, {"GET", "/api/route", "", 405},
		{"POST", "/api/missing", "", 404}, {"OPTIONS", "/api/route", "", 204},
		{"POST", "/api/route", strings.Repeat(" ", 65537), 413},
		{"POST", "/api/graph", `{"waypoints":[0,0,1,1]}`, 413},
		{"POST", "/api/platforms", `{"waypoints":[0,0,null,0]}`, 422},
		{"POST", "/api/levels", `{"waypoints":[2,1,0,0]}`, 422},
		{"POST", "/api/route", testCar + "{}", 422},
		{"POST", "/api/route", `{"start":{"lat":0},"destination":{"lat":0,"lng":0}}`, 422},
		{"POST", "/api/route", `{` + testPair + `,"uturn":null}`, 422},
		{"POST", "/api/route", `{` + testPair + `,"footSpeed":11}`, 422},
		{"POST", "/api/route", `{` + testPair + `,"max":0}`, 422},
		{"POST", "/api/route", `{` + testPair + `,"routing":"alt"}`, 400},
	} {
		w := apiCall(s, tc.method, tc.path, tc.body)
		if w.Code != tc.want || w.Header().Get("Access-Control-Allow-Origin") != "*" ||
			tc.want != 204 && !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s %s want %d, got %d %s", tc.method, tc.path, tc.want, w.Code, w.Body)
		}
	}
}

func TestAPIConcurrency(t *testing.T) {
	s := testAPI()
	s.limit = 1
	if w := apiCall(s, "POST", "/api/route", testCar); w.Code != 503 || !strings.Contains(w.Body.String(), "expansion") {
		t.Fatal(w)
	}
	s.limit = 100
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", "/api/route", strings.NewReader(testCar)).WithContext(ctx))
	if w.Code != 504 {
		t.Fatal(w.Code)
	}
	for range cap(s.slots) {
		s.slots <- struct{}{}
	}
	if apiCall(s, "POST", "/api/route", testCar).Code != 503 || apiCall(s, "GET", "/api/health", "").Code != 200 {
		t.Fatal("overload")
	}
	for range cap(s.slots) {
		<-s.slots
	}
	var wg sync.WaitGroup
	for _, body := range []string{testCar, `{` + testPair + `,"profile":"foot","footSpeed":2}`} {
		want := apiCall(s, http.MethodPost, "/api/route", body).Body.String()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 8 {
				w := apiCall(s, http.MethodPost, "/api/route", body)
				if w.Code != 200 || w.Body.String() != want {
					t.Error("shared request state")
				}
			}
		}()
	}
	wg.Wait()
}

func TestAPILevels(t *testing.T) {
	s := testAPI()
	n := s.net
	p := routeSearch{network: n, profile: "foot", g: n.modes["foot"]}
	n.from[1], n.to[1] = 33, 37
	if p.nextLevels(1, 1, 37, true) != 0 {
		t.Fatal("crossed floors")
	}
	n.steps[1] = 1
	if p.nextLevels(1, 1, 33, true) != 1<<37 {
		t.Fatal("stairs")
	}
	n.steps[1], n.ramp[1] = 0, 1
	if p.nextLevels(1, 1, 37, true) != 1<<33 || p.nextLevels(1, 1, 41, true) != 0 {
		t.Fatal("ramp")
	}
	n.nodeElevator[1] = 1
	n.multi = []byte{0, 1, 0, 0}
	n.elevNodes = []uint32{1}
	n.elevBits = []uint64{1<<33 | 1<<37 | 1<<41}
	if p.nextLevels(1, 1, 33, true) != n.elevBits[0] {
		t.Fatal("elevator")
	}
}

func TestAPIFallback(t *testing.T) {
	s := testAPI()
	g := s.net.modes["car"]
	g.oneway[0] = 1
	search := routeSearch{network: s.net, g: g, profile: "car", remaining: 1, maxCost: 3600}
	origin := candidate{links: []accessLeg{{at: 1, cost: 1}}}
	goals := []candidate{{links: []accessLeg{{at: 0}}}, {links: []accessLeg{{at: 1, cost: 2}}}}
	_, end, err := search.shortest(context.Background(), origin, goals, location{}, 10)
	if err != nil || end.at != 1 {
		t.Fatal(end, err)
	}
}

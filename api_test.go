package wayrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"wayrouter/app/services"
	"wayrouter/internal/testnet"
	"wayrouter/routes"
)

func testAPI(t *testing.T, flags map[string][]byte) http.Handler {
	t.Helper()
	h, err := OpenAPI(testnet.Write(t, flags), 2, 100)
	check(t, err)
	return h
}

type metadata struct {
	Distance float64
	Duration int
}
type segment struct {
	Level          float64
	ID             int64 `json:"osm_way_id"`
	Name           string
	Cost, Distance int
}

const testPair = `"start":{"lat":0,"lng":0.0005},"destination":{"lat":0,"lng":0.0055}`
const testCar = `{` + testPair + `,"profile":"car","uturn":false}`

func apiCall(s http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestAPIRestrictions(t *testing.T) {
	s := testAPI(t, nil)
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
	s = testAPI(t, map[string][]byte{"way_oneway_reverse": {0, 1, 0}})
	call(testCar, 404)
	call(backward, 200)
	s = testAPI(t, map[string][]byte{"way_car": {1, 0, 1}})
	call(testCar, 404)
	s = testAPI(t, map[string][]byte{"node_car": {1, 1, 0, 1}})
	call(testCar, 404)
	s = testAPI(t, map[string][]byte{"way_is_destination": {0, 1, 0}})
	call(`{`+testPair+`,"profile":"car","max":200}`, 404)
	call(testCar, 200)
}

func TestAPIValidation(t *testing.T) {
	s := testAPI(t, nil)
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/health", "", 200}, {"GET", "/api/route", "", 405},
		{"POST", "/api/route/", testCar, 404}, {"POST", "/api//route", testCar, 404},
		{"OPTIONS", "/api/missing", "", 404}, {"HEAD", "/api/health", "", 405},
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
	dir := testnet.Write(t, nil)
	s, err := OpenAPI(dir, 2, 1)
	check(t, err)
	if w := apiCall(s, "POST", "/api/route", testCar); w.Code != 503 || !strings.Contains(w.Body.String(), "expansion") {
		t.Fatal(w)
	}
	svc, err := services.Open(dir, "", 2, 100)
	check(t, err)
	s = routes.Web(svc)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", "/api/route", strings.NewReader(testCar)).WithContext(ctx))
	if w.Code != 504 {
		t.Fatal(w.Code)
	}
	var releases []func()
	for range 2 {
		release, ok := svc.Acquire()
		if !ok {
			t.Fatal("leaked slot")
		}
		releases = append(releases, release)
	}
	if apiCall(s, "POST", "/api/route", testCar).Code != 503 ||
		apiCall(s, "POST", "/api/levels", `{"waypoints":[0,0,0,0]}`).Code != 503 ||
		apiCall(s, "GET", "/api/health", "").Code != 200 {
		t.Fatal("overload")
	}
	for _, release := range releases {
		release()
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

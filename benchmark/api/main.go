// Replay the offline Python contract against a separately started local Go process.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type sample struct {
	Case, Path string
	Request    json.RawMessage
	Status     int
	Python     json.RawMessage
}
type result struct {
	status, count, duration, distance, named int
	name, comparison                         string
	body                                     []byte
	elapsed                                  time.Duration
}

var client = http.Client{Timeout: 30 * time.Second}
var port = flag.Int("port", 8401, "local go-osr port")

func run(s sample) result {
	url := fmt.Sprintf("http://localhost:%d%s", *port, s.Path)
	var resp *http.Response
	var err error
	begin := time.Now()
	if s.Path == "/api/health" {
		resp, err = client.Get(url)
	} else {
		resp, err = client.Post(url, "application/json", bytes.NewReader(s.Request))
	}
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatal(err)
	}
	r := result{status: resp.StatusCode, body: body, elapsed: time.Since(begin)}
	r.comparison = "match"
	var wantRoute struct {
		Duration, Features int
		Distance           float64
		Ways, Denied       []int64
		Shape              string
	}
	if s.Path == "/api/route" && s.Status == 200 {
		if err := json.Unmarshal(s.Python, &wantRoute); err != nil {
			log.Fatal(err)
		}
	}
	if (s.Case == "bj03-bike" || s.Case == "bj03-car") && len(wantRoute.Denied) > 0 {
		var v struct{ Detail string }
		if r.status != 404 || json.Unmarshal(body, &v) != nil || v.Detail != "could not find a valid path" {
			log.Fatalf("%s: expected access refusal, got %d", s.Case, r.status)
		}
		r.comparison = "access-404"
		return r
	}
	if r.status != s.Status {
		log.Fatalf("%s: HTTP %d, expected %d, %.150s", s.Case, r.status, s.Status, body)
	}
	if r.status != 200 || s.Path == "/api/health" || s.Path == "/api/levels" {
		var got, want any
		if json.Unmarshal(body, &got) != nil || json.Unmarshal(s.Python, &want) != nil {
			log.Fatal(s.Case)
		}
		if r.status == 422 {
			if _, ok := got.(map[string]any)["detail"].([]any); !ok {
				log.Fatal(s.Case)
			}
		} else if !reflect.DeepEqual(got, want) {
			log.Fatalf("%s: %.120s", s.Case, body)
		}
		return r
	}
	var fc struct {
		Type     string
		Metadata *struct {
			Duration int
			Distance float64
		}
		Features []struct {
			Type       string
			Properties struct {
				ID       int64 `json:"osm_way_id"`
				Name     string
				Distance int
			}
			Geometry struct {
				Type        string
				Coordinates json.RawMessage
			}
		}
	}
	if json.Unmarshal(body, &fc) != nil || fc.Type != "FeatureCollection" {
		log.Fatal(s.Case)
	}
	r.count = len(fc.Features)
	if s.Path != "/api/route" {
		var want struct{ Features int }
		if json.Unmarshal(s.Python, &want) != nil || r.count != want.Features {
			log.Fatalf("%s count: %d", s.Case, r.count)
		}
		return r
	}
	if fc.Metadata == nil || r.count == 0 {
		log.Fatal(s.Case)
	}
	r.duration, r.distance = fc.Metadata.Duration, int(fc.Metadata.Distance)
	var req struct {
		Start, Destination struct{ Lng, Lat float64 }
		Direction          string
	}
	if json.Unmarshal(s.Request, &req) != nil {
		log.Fatal(s.Case)
	}
	if req.Direction == "backward" {
		req.Start, req.Destination = req.Destination, req.Start
	}
	prev := [2]float64{req.Start.Lng, req.Start.Lat}
	var ids []int64
	shape := sha256.New()
	sum := 0
	for i, f := range fc.Features {
		var pts [][2]float64
		if f.Type != "Feature" || f.Geometry.Type != "LineString" || json.Unmarshal(f.Geometry.Coordinates, &pts) != nil || len(pts) < 2 || prev != pts[0] {
			log.Fatalf("%s: invalid or disconnected geometry at %d", s.Case, i)
		}
		prev = pts[len(pts)-1]
		sum += f.Properties.Distance
		if id := f.Properties.ID; id != 0 {
			if slices.Contains(wantRoute.Denied, id) {
				log.Fatalf("%s: denied way %d", s.Case, id)
			}
			ids = append(ids, id)
			binary.Write(shape, binary.LittleEndian, uint32(len(pts)))
			// Python backward reconstruction leaves each road in search order.
			if req.Direction == "backward" {
				slices.Reverse(pts)
				r.comparison = "reversed-lines"
			}
			binary.Write(shape, binary.LittleEndian, pts)
		}
		if f.Properties.Name != "" {
			if f.Properties.ID <= 0 {
				log.Fatal(s.Case)
			}
			r.named++
			if r.name == "" {
				r.name = f.Properties.Name
			}
		}
	}
	if prev != [2]float64{req.Destination.Lng, req.Destination.Lat} || sum != r.distance || r.duration <= 0 {
		log.Fatal(s.Case)
	}
	if s.Case == "bj08-bike" && len(wantRoute.Denied) > 0 {
		r.comparison = "access-detour"
		if float64(r.distance) <= wantRoute.Distance || r.named == 0 {
			log.Fatal(s.Case)
		}
	} else if float64(r.distance) != wantRoute.Distance || r.duration != wantRoute.Duration || r.count != wantRoute.Features ||
		!slices.Equal(ids, wantRoute.Ways) || fmt.Sprintf("%x", shape.Sum(nil)) != wantRoute.Shape {
		log.Fatalf("%s: mismatch distance=%d duration=%d count=%d ways=%t", s.Case, r.distance, r.duration, r.count, slices.Equal(ids, wantRoute.Ways))
	}
	return r
}

func main() {
	flag.Parse()
	f, err := os.Open("benchmark/api/python.jsonl")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	refs := map[string]result{}
	var workload []sample
	w := csv.NewWriter(os.Stdout)
	w.Write([]string{"case", "status", "features", "distance_m", "duration_s", "named", "first_name", "clients", "wall_us", "comparison"})
	record := func(s sample, r result, clients int) {
		num := strconv.Itoa
		row := []string{s.Case, num(r.status), num(r.count), "", "", "", "", num(clients), strconv.FormatInt(r.elapsed.Microseconds(), 10), r.comparison}
		if s.Path == "/api/route" && r.status == 200 {
			row[3], row[4], row[5], row[6] = num(r.distance), num(r.duration), num(r.named), r.name
		}
		w.Write(row)
		w.Flush()
		if err := w.Error(); err != nil {
			log.Fatal(err)
		}
	}
	for scan.Scan() {
		var s sample
		if err := json.Unmarshal(scan.Bytes(), &s); err != nil {
			log.Fatal(err)
		}
		r := run(s)
		record(s, r, 0)
		refs[s.Case] = r
		if strings.HasPrefix(s.Case, "bj") {
			workload = append(workload, s)
		}
	}
	if scan.Err() != nil || len(refs) != 30 || len(workload) != 12 {
		log.Fatal("incomplete reference")
	}
	if refs["bj01-car"].name != "太平庄中街" {
		log.Fatal("expected named road")
	}
	for _, clients := range []int{1, 4} {
		var times []time.Duration
		start := time.Now()
		for round := 0; round < 3; round++ {
			for i := 0; i < len(workload); i += clients {
				type reply struct {
					s sample
					r result
				}
				ch := make(chan reply, clients)
				for _, s := range workload[i : i+clients] {
					go func(s sample) { ch <- reply{s, run(s)} }(s)
				}
				for range clients {
					a := <-ch
					if !bytes.Equal(a.r.body, refs[a.s.Case].body) {
						log.Fatal("non-deterministic: ", a.s.Case)
					}
					record(a.s, a.r, clients)
					times = append(times, a.r.elapsed)
				}
			}
		}
		elapsed := time.Since(start)
		slices.Sort(times)
		fmt.Fprintf(os.Stderr, "clients=%d requests=%d total_us=%d p50_us=%d p95_us=%d\n", clients, len(times), elapsed.Microseconds(), times[17].Microseconds(), times[34].Microseconds())
	}
}

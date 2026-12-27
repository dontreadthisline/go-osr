package wayrouter

import (
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"wayrouter/internal/routing"
)

// TestRegions is an opt-in spatial generalisation check. It emits every
// attempted endpoint pair, including snap failures and budget exclusions.
func TestRegions(t *testing.T) {
	out := os.Getenv("OSR_REGIONS")
	if out == "" {
		t.Skip("set OSR_REGIONS, OSR_DATA, OSR_BENCH_MODE")
	}
	if runtime.GOMAXPROCS(0) != 1 {
		t.Fatal("set GOMAXPROCS=1")
	}
	mode := os.Getenv("OSR_BENCH_MODE")
	base, err := Open(os.Getenv("OSR_DATA"), mode, nil)
	check(t, err)
	check(t, os.MkdirAll(out, 0755))
	f, err := os.OpenFile(filepath.Join(out, mode+".csv"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	check(t, err)
	defer func() { check(t, f.Close()) }()
	write := func(format string, values ...any) { _, e := fmt.Fprintf(f, format, values...); check(t, e) }
	write("city,km,azimuth,from_x,from_y,to_x,to_y,algorithm,rep,status,wall_ns,alloc_bytes,expanded,distance_m,delta_m,delta_pct\n")
	for _, city := range []struct {
		name   string
		origin Point
	}{{"Beijing", Point{116.42, 39.93}}, {"Shanghai", Point{121.48, 31.23}}, {"Shenzhen", Point{114.05, 22.54}}} {
		const rad = math.Pi / 180
		const meters = 6371008.8 * rad
		at := func(km, angle float64) Point {
			a := angle * rad
			return Point{city.origin[0] + math.Sin(a)*km*1000/(meters*math.Cos(city.origin[1]*rad)), city.origin[1] + math.Cos(a)*km*1000/meters}
		}
		var seeds []Point
		for i := 0; i < 8; i++ {
			p := at(3, float64(45*i))
			if routing.CanSeed(base, p) {
				seeds = append(seeds, p)
			}
		}
		start := time.Now()
		r, e := base.WithLandmarks(seeds, 7500)
		check(t, e)
		t.Log(city.name, "index", routing.Stats(r).Landmarks, time.Since(start))
		for _, km := range []float64{0.5, 2, 6, 12} {
			for a := 15; a < 360; a += 45 {
				tr := trip{fmt.Sprintf("%s/%.1f/%d", city.name, km, a), "", city.origin, at(km, float64(a))}
				prefix := fmt.Sprintf("%s,%.1f,%d,%.8f,%.8f,%.8f,%.8f", city.name, km, a, tr.a[0], tr.a[1], tr.b[0], tr.b[1])
				ref, err := r.SearchLimit(tr.a, tr.b, Dijkstra, expansionCap)
				if errors.Is(err, ErrSnap) || errors.Is(err, ErrLimit) {
					write("%s,dijkstra,0,%s,,,,,,\n", prefix, err)
					continue
				}
				if err != nil && err != ErrUnreachable {
					t.Fatal(err)
				}
				algs := []Algorithm{AStar, Dijkstra, Bidirectional, Weighted, ALT}
				for rep := 0; rep <= 5; rep++ {
					for j := range algs {
						alg := algs[(rep+j+a/45)%len(algs)]
						obs := measure(t, r, tr, alg, ref, err)
						if rep == 0 {
							continue
						}
						status := "ok"
						if !obs.reachable {
							status = "unreachable"
						}
						write("%s,%s,%d,%s,%d,%d,%d,%.6f,%.6f,%.6f\n", prefix, alg, rep, status, obs.wall, obs.alloc, obs.expanded, obs.dist, obs.delta, obs.pct)
					}
				}
			}
			t.Log(city.name, km, "done")
		}
	}
}

// TestRegionLimits follows up only on capped Dijkstra runs. Do not pool
// these single cold requests with the five warm timing repetitions.
func TestRegionLimits(t *testing.T) {
	dir := os.Getenv("OSR_FOLLOWUP")
	if dir == "" {
		t.Skip("set OSR_FOLLOWUP to the directory of TestRegions results")
	}
	mode := os.Getenv("OSR_BENCH_MODE")
	r, e := Open(os.Getenv("OSR_DATA"), mode, nil)
	check(t, e)
	src, e := os.Open(filepath.Join(dir, mode+".csv"))
	check(t, e)
	defer src.Close()
	records, e := csv.NewReader(src).ReadAll()
	check(t, e)
	f, e := os.OpenFile(filepath.Join(dir, mode+"-cap.csv"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	check(t, e)
	defer func() { check(t, f.Close()) }()
	_, e = fmt.Fprintln(f, "city,km,azimuth,algorithm,cap,status,meters,expanded")
	check(t, e)
	for _, v := range records[1:] {
		if v[9] != ErrLimit.Error() {
			continue
		}
		var coords [4]float64
		for i := range coords {
			coords[i], e = strconv.ParseFloat(v[i+3], 64)
			check(t, e)
		}
		a, b := Point{coords[0], coords[1]}, Point{coords[2], coords[3]}
		var fast Route
		var fastErr error
		for _, alg := range []Algorithm{AStar, Dijkstra} {
			cap := 150000
			if alg == Dijkstra {
				cap = 500000
			}
			route, err := r.SearchLimit(a, b, alg, cap)
			status := "ok"
			if err != nil {
				if !errors.Is(err, ErrLimit) && !errors.Is(err, ErrUnreachable) {
					t.Fatal(err)
				}
				status = err.Error()
			}
			if alg == AStar {
				fast, fastErr = route, err
			} else if fastErr != ErrLimit && err != ErrLimit && (err != fastErr || math.Abs(route.Meters-fast.Meters) > 0.0001) {
				t.Fatal("inconsistent follow-up", v[:3])
			}
			_, e = fmt.Fprintf(f, "%s,%s,%s,%s,%d,%s,%.6f,%d\n", v[0], v[1], v[2], alg, cap, status, route.Meters, route.Expanded)
			check(t, e)
		}
	}
}

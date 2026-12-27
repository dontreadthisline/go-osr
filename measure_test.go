package wayrouter

import (
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"wayrouter/internal/routing"
)

const warmups = 2
const samples = 25
const expansionCap = 150000

// Fixed anchors in the two study areas, independent of query endpoints.
var benchmarkSeeds = []Point{{116.4, 40.06}, {116.43, 40.08}, {116.4, 39.93}, {116.45, 39.91}}

const benchmarkRadius = 6000

type trip struct {
	id, band string
	a, b     Point
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readTrips(t *testing.T) []trip {
	f, err := os.Open("benchmark/routes.csv")
	check(t, err)
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	check(t, err)
	var trips []trip
	for _, row := range rows[1:] {
		var v [4]float64
		for i, s := range row[2:] {
			v[i], err = strconv.ParseFloat(s, 64)
			check(t, err)
		}
		tr := trip{row[0], row[1], Point{v[0], v[1]}, Point{v[2], v[3]}}
		d := routing.Distance(tr.a, tr.b)
		band := "short"
		if d >= 3000 {
			band = "long"
		} else if d >= 1000 {
			band = "medium"
		}
		if band != tr.band {
			t.Fatalf("wrong band %s: %.1fm", tr.id, d)
		}
		trips = append(trips, tr)
	}
	return trips
}

func usage(t *testing.T) (int64, int64) {
	var u syscall.Rusage
	check(t, syscall.Getrusage(syscall.RUSAGE_SELF, &u))
	return (u.Utime.Nano() + u.Stime.Nano()) / 1000, u.Maxrss
}

type observation struct {
	wall, cpu        int64
	alloc            uint64
	expanded         int
	reachable, same  bool
	dist, delta, pct float64
}

func measure(t *testing.T, r *Router, tr trip, alg Algorithm, ref Route, refErr error) observation {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	cpu, _ := usage(t)
	start := time.Now()
	path, err := r.SearchLimit(tr.a, tr.b, alg, expansionCap)
	elapsed := time.Since(start)
	end, _ := usage(t)
	runtime.ReadMemStats(&after)
	o := observation{wall: elapsed.Nanoseconds(), cpu: end - cpu, alloc: after.TotalAlloc - before.TotalAlloc, expanded: path.Expanded, reachable: err == nil, same: err == refErr}
	if err != nil && err != ErrUnreachable {
		t.Fatal(tr.id, alg, err)
	}
	if !o.same {
		t.Fatal(tr.id, alg, "reachability mismatch")
	}
	if o.reachable {
		o.dist = path.Meters
		o.delta = path.Meters - ref.Meters
		if ref.Meters > 0 {
			o.pct = o.delta / ref.Meters * 100
		}
		maxCost := ref.Meters
		if alg == Weighted {
			maxCost *= Weight
		}
		if o.delta < -1e-4 || path.Meters > maxCost+1e-4 {
			t.Fatal(tr.id, alg, "distance mismatch", path.Meters, ref.Meters)
		}
	}
	return o
}

type group struct {
	band string
	alg  Algorithm
}

func summarize(f io.Writer, k group, obs []observation) {
	n := len(obs)
	wall, cpu := make([]int64, n), make([]int64, n)
	var alloc uint64
	var expanded, same, reachable int
	var maxDelta, maxPct float64
	for i, o := range obs {
		wall[i], cpu[i] = o.wall, o.cpu
		alloc += o.alloc
		expanded += o.expanded
		if o.same {
			same++
		}
		if o.reachable {
			reachable++
		}
		maxDelta = max(maxDelta, math.Abs(o.delta))
		maxPct = max(maxPct, math.Abs(o.pct))
	}
	slices.Sort(wall)
	slices.Sort(cpu)
	p50, p95 := (n-1)/2, (95*n+99)/100-1
	fmt.Fprintf(f, "%s,%s,%d,%d,%d,%.3f,%.3f,%.3f,%.3f,%.1f,%.1f,%.6f,%.6f\n", k.band, k.alg, n, reachable, same, float64(wall[p50])/1e6, float64(wall[p95])/1e6, float64(cpu[p50])/1e3, float64(cpu[p95])/1e3, float64(alloc)/float64(n), float64(expanded)/float64(n), maxDelta, maxPct)
}

// Use a fresh test process per mode. The target files must not exist.
func TestMeasure(t *testing.T) {
	mode := os.Getenv("OSR_BENCH_MODE")
	if mode == "" {
		t.Skip("set OSR_BENCH_MODE and OSR_OUT")
	}
	dir, out := os.Getenv("OSR_DATA"), os.Getenv("OSR_OUT")
	if dir == "" || out == "" || runtime.GOMAXPROCS(0) != 1 {
		t.Fatal("set OSR_DATA, OSR_OUT and GOMAXPROCS=1")
	}
	trips := readTrips(t)
	runtime.GC()
	cpu, _ := usage(t)
	start := time.Now()
	r, err := Open(dir, mode, nil)
	elapsed := time.Since(start)
	stop, peak := usage(t)
	check(t, err)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("%s preprocess %s heap %d", mode, elapsed, m.HeapAlloc)
	prefix, selected := mode, baseAlgorithms
	var landmarkStats string
	if os.Getenv("OSR_ALT") == "1" {
		prefix, selected = mode+"-alt", []Algorithm{ALT}
		beginCPU, _ := usage(t)
		begin := time.Now()
		r, err = r.WithLandmarks(benchmarkSeeds, benchmarkRadius)
		wall := time.Since(begin)
		endCPU, rss := usage(t)
		check(t, err)
		runtime.GC()
		var indexed runtime.MemStats
		runtime.ReadMemStats(&indexed)
		stats := routing.Stats(r)
		landmarkStats = fmt.Sprintf("%s,%d,%d,%d,%.3f,%.3f,%d,%d", mode, stats.Landmarks, benchmarkRadius, stats.Entries, float64(wall)/1e6, float64(endCPU-beginCPU)/1e3, indexed.HeapAlloc, rss)
		t.Log("landmarks", landmarkStats)
	}
	baseline := make([]Route, len(trips))
	status := make([]error, len(trips))
	for i, tr := range trips {
		ref, e := r.SearchLimit(tr.a, tr.b, Dijkstra, expansionCap)
		if e != nil && e != ErrUnreachable {
			t.Fatal(tr.id, e)
		}
		t.Logf("%s %.2fm expanded=%d", tr.id, ref.Meters, ref.Expanded)
		baseline[i], status[i] = ref, e
	}
	if os.Getenv("OSR_PROBE") == "1" {
		return
	}
	check(t, os.MkdirAll(out, 0755))
	create := func(s string) *os.File {
		f, err := os.OpenFile(filepath.Join(out, prefix+"-"+s+".csv"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		check(t, err)
		t.Cleanup(func() { check(t, f.Close()) })
		return f
	}
	if landmarkStats != "" {
		index := create("landmarks")
		_, err = fmt.Fprintln(index, "mode,landmarks,radius_m,entries,index_wall_ms,index_cpu_ms,heap_with_index_after_gc_bytes,index_peak_rss_kib")
		check(t, err)
		_, err = fmt.Fprintln(index, landmarkStats)
		check(t, err)
	}
	raw := create("raw")
	summary := create("summary")
	meta := create("preprocess")
	fmt.Fprintln(raw, "trip,band,algorithm,run,wall_ns,cpu_us,alloc_bytes,expanded,reachable,same_reach,meters,delta_m,delta_pct")
	fmt.Fprintln(summary, "band,algorithm,n,reachable,same_reach,wall_p50_ms,wall_p95_ms,cpu_p50_ms,cpu_p95_ms,mean_alloc_bytes,mean_expanded,max_abs_delta_m,max_abs_delta_pct")
	results := map[group][]observation{}
	for run := -warmups; run < samples; run++ {
		for i, tr := range trips {
			for j := range selected {
				alg := selected[(run+warmups+i+j)%len(selected)]
				o := measure(t, r, tr, alg, baseline[i], status[i])
				if run < 0 {
					continue
				}
				k := group{tr.band, alg}
				results[k] = append(results[k], o)
				_, err = fmt.Fprintf(raw, "%s,%s,%s,%d,%d,%d,%d,%d,%t,%t,", tr.id, tr.band, alg, run+1, o.wall, o.cpu, o.alloc, o.expanded, o.reachable, o.same)
				check(t, err)
				if o.reachable {
					_, err = fmt.Fprintf(raw, "%.9f,%.9f,%.9f\n", o.dist, o.delta, o.pct)
				} else {
					_, err = fmt.Fprintln(raw, ",,")
				}
				check(t, err)
			}
		}
	}
	_, totalPeak := usage(t)
	for _, band := range []string{"short", "medium", "long"} {
		for _, alg := range selected {
			k := group{band, alg}
			summarize(summary, k, results[k])
		}
	}
	manifest, err := os.Open(filepath.Join(dir, "manifest.json"))
	check(t, err)
	defer manifest.Close()
	h := sha256.New()
	_, err = io.Copy(h, manifest)
	check(t, err)
	fmt.Fprintln(meta, "mode,go,arch,ways,nodes,manifest_sha256,open_wall_ms,open_cpu_ms,heap_after_gc_bytes,open_peak_rss_kib,total_peak_rss_kib,warmups,runs,expansion_cap")
	stats := routing.Stats(r)
	_, err = fmt.Fprintf(meta, "%s,%s,%s,%d,%d,%x,%.3f,%.3f,%d,%d,%d,%d,%d,%d\n", mode, runtime.Version(), runtime.GOARCH, stats.Ways, stats.Nodes, h.Sum(nil), float64(elapsed)/1e6, float64(stop-cpu)/1e3, m.HeapAlloc, peak, totalPeak, warmups, samples, expansionCap)
	check(t, err)
}

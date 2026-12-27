package wayrouter

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestResults checks both batches against the same Dijkstra observations.
// It also works offline, without opening the extract.
func TestResults(t *testing.T) {
	dir := os.Getenv("OSR_RESULTS")
	if dir == "" {
		dir = "benchmark/results"
	}
	read := func(name string) [][]string {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name+".csv"))
		check(t, err)
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		check(t, err)
		if len(rows) < 2 {
			t.Fatalf("empty %s", name)
		}
		return rows[1:]
	}
	number := func(s string) float64 {
		n, err := strconv.ParseFloat(s, 64)
		check(t, err)
		if math.IsNaN(n) || math.IsInf(n, 0) {
			t.Fatal(s)
		}
		return n
	}
	integer := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		check(t, err)
		if n < 0 {
			t.Fatal(s)
		}
		return n
	}
	bands := map[string]string{}
	for _, tr := range readTrips(t) {
		bands[tr.id] = tr.band
	}
	var manifest string
	for _, mode := range []string{"bike", "car"} {
		ref := map[string]string{}
		for _, row := range read(mode + "-raw") {
			if Algorithm(row[2]) == Dijkstra && row[3] == "1" {
				ref[row[0]] = row[10]
			}
		}
		if len(ref) != len(bands) {
			t.Fatal(mode, "missing reference")
		}
		for _, prefix := range []string{mode, mode + "-alt"} {
			selected := baseAlgorithms
			if prefix != mode {
				selected = []Algorithm{ALT}
			}
			meta := read(prefix + "-preprocess")[0]
			if manifest == "" {
				manifest = meta[5]
			}
			if len(manifest) != 64 || meta[5] != manifest || meta[0] != mode || integer(meta[11]) != warmups || integer(meta[12]) != samples || integer(meta[13]) != expansionCap {
				t.Fatal(prefix, "inconsistent metadata")
			}
			groups := map[group][]observation{}
			type key struct {
				id  string
				alg Algorithm
				run int64
			}
			seen := map[key]bool{}
			for _, row := range read(prefix + "-raw") {
				k := key{row[0], Algorithm(row[2]), integer(row[3])}
				base, ok := ref[k.id]
				if seen[k] || !ok || bands[k.id] != row[1] || !slices.Contains(selected, k.alg) || k.run < 1 || k.run > samples {
					t.Fatal(prefix, k)
				}
				seen[k] = true
				o := observation{wall: integer(row[4]), cpu: integer(row[5]), alloc: uint64(integer(row[6])), expanded: int(integer(row[7])), reachable: base != "", same: true}
				if o.wall == 0 || o.expanded > expansionCap || row[8] != strconv.FormatBool(o.reachable) || row[9] != "true" {
					t.Fatal(prefix, k, "invalid observation")
				}
				if o.reachable {
					d := number(base)
					o.dist = number(row[10])
					o.delta = o.dist - d
					if d > 0 {
						o.pct = 100 * o.delta / d
					}
					maxDelta := 0.
					if k.alg == Weighted {
						maxDelta = (Weight - 1) * d
					}
					if o.delta < -1e-4 || o.delta > maxDelta+1e-4 || math.Abs(o.delta-number(row[11])) > 2e-9 || math.Abs(o.pct-number(row[12])) > 2e-8 {
						t.Fatal(prefix, k, "distance mismatch")
					}
				} else if row[10]+row[11]+row[12] != "" {
					t.Fatal(prefix, k, "unreachable with distance")
				}
				g := group{row[1], k.alg}
				groups[g] = append(groups[g], o)
			}
			if len(seen) != len(bands)*samples*len(selected) {
				t.Fatal(prefix, "missing observations")
			}
			for _, s := range read(prefix + "-summary") {
				g := group{s[0], Algorithm(s[1])}
				if len(groups[g]) == 0 {
					t.Fatal(prefix, g, "unexpected summary")
				}
				var b strings.Builder
				summarize(&b, g, groups[g])
				if strings.TrimSpace(b.String()) != strings.Join(s, ",") {
					t.Fatal(prefix, g, "summary mismatch", b.String())
				}
				delete(groups, g)
			}
			if len(groups) != 0 {
				t.Fatal(prefix, "missing summaries")
			}
			t.Log(prefix, len(seen), "observations verified")
		}
	}
}

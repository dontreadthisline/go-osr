package network_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wayrouter/internal/network"
	"wayrouter/internal/testnet"
)

func TestProfileViews(t *testing.T) {
	dir := testnet.Write(t, map[string][]byte{
		"way_foot":  {1, 0, 1},
		"way_steps": {0, 1, 0},
	})
	n, err := network.LoadExtract(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	foot, chair := n.Modes["foot"], n.Modes["wheelchair"]
	if n.FootAccess[1] != 0 || foot.WayAccess[1] != 1 || chair.WayAccess[1] != 0 {
		t.Fatal("walking can use the bike way, wheelchair cannot use steps")
	}
	if foot.OneWay[1] != 0 || n.Modes["car"].OneWay[1] != 1 || &foot.Lng[0] != &chair.Lng[0] {
		t.Fatal("profiles must share geometry and keep independent restrictions")
	}
}

func TestInvalidExtract(t *testing.T) {
	dir := testnet.Write(t, map[string][]byte{"way_bike": {1}})
	if _, err := network.LoadExtract(dir, ""); err == nil || !strings.Contains(err.Error(), "way_bike") {
		t.Fatalf("truncated access column: %v", err)
	}
	dir = testnet.Write(t, nil)
	// Change one ID before opening the extract, keeping the old navigation file.
	f, err := os.OpenFile(filepath.Join(dir, "way_osm_id.npy"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteAt([]byte{42}, 128)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	if _, err := network.LoadExtract(dir, dir); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("mismatched navigation data: %v", err)
	}
}

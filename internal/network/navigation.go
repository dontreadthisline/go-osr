package network

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

type Tags struct {
	Highway     string `json:"highway"`
	Ref         string `json:"ref"`
	Destination string `json:"destination"`
	Forward     string `json:"forward"`
	Backward    string `json:"backward"`
	Roundabout  bool   `json:"roundabout"`
}
type navData struct {
	Version  int    `json:"version"`
	WayHash  string `json:"way_sha256"`
	CodeHash string `json:"code_sha256"`
	Rows     []Tags `json:"rows"`
	codes    []uint32
}

func columnHash[T int64 | uint32](xs []T) string {
	var item T
	b := unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(xs))), len(xs)*int(unsafe.Sizeof(item)))
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (n *Extract) loadNavigation(dir string) error {
	buf, err := os.ReadFile(filepath.Join(dir, "nav.json"))
	if err != nil {
		return err
	}
	var nav navData
	if err = json.Unmarshal(buf, &nav); err != nil {
		return err
	}
	ids := n.Modes["car"].OSM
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

// TagsFor looks up a way by extract index. A missing sidecar gives no tags.
func (n *Columns) TagsFor(w int) Tags {
	if n.nav == nil {
		return Tags{}
	}
	return n.nav.Rows[n.nav.codes[w]]
}

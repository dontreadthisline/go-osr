// Package network reads immutable road columns and indexes way bounding boxes.
package network

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// The extract is immutable for the lifetime of the server. Only touched pages
// of the national arrays need to be resident. The process owns these mappings.
func array[T byte | uint16 | uint32 | uint64 | int32 | int64 | float32](dir, name, dtype string) ([]T, error) {
	f, err := os.Open(filepath.Join(dir, name+".npy"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < 10 {
		return nil, fmt.Errorf("%s: truncated npy", name)
	}
	b, err := syscall.Mmap(int(f.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	var zero T
	width := int(unsafe.Sizeof(zero))
	offset := 10 + int(binary.LittleEndian.Uint16(b[8:10]))
	if string(b[:8]) != "\x93NUMPY\x01\x00" || offset > len(b) || offset%width != 0 || (len(b)-offset)%width != 0 ||
		!strings.Contains(string(b[10:offset]), "'descr': '"+dtype+"'") || !strings.Contains(string(b[10:offset]), "'fortran_order': False") {
		return nil, fmt.Errorf("%s: expected C-order NPY v1 %s", name, dtype)
	}
	if offset == len(b) {
		return []T{}, nil
	}
	return unsafe.Slice((*T)(unsafe.Pointer(&b[offset])), (len(b)-offset)/width), nil
}

func loadColumn[T byte | uint16 | int32 | uint32 | uint64 | int64 | float32](dir, name, dtype string, n int, dst *[]T) error {
	v, err := array[T](dir, name, dtype)
	if err != nil {
		return err
	}
	if n >= 0 && len(v) != n {
		return fmt.Errorf("%s: expected %d values, got %d", name, n, len(v))
	}
	*dst = v
	return nil
}

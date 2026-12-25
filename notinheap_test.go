//go:build cgo

package schema

import (
	"os"
	"os/exec"
	"reflect"
	"runtime/cgo"
	"strconv"
	"testing"
	"unsafe"
)

// notInHeap is as cgo makes the types of C that it does not know in full. Values of it are
// never on Go's heap, and an interface holds a pointer to one in a way of its own.
type notInHeap struct {
	_ cgo.Incomplete `schema:"-"`
	A int            `schema:"a"`
	B string         `schema:"b"`
	L []int          `schema:"l"`
	D int            `schema:"d,default:7"`
	T notInHeapPart  `schema:"t"`
}

type notInHeapPart struct{ N int }

var (
	outside       notInHeap
	outsideNested struct {
		A    int       `schema:"a"`
		In   notInHeap `schema:"in"`
		Omit notInHeap `schema:"omit,omitempty"`
		Z    int       `schema:"z"`
	}
)

// It runs first in a process of its own, which a pointer to the wrong memory can crash.
func TestStructsNotInHeap(t *testing.T) {
	t.Parallel()
	if os.Getenv("SCHEMA_NOT_IN_HEAP") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestStructsNotInHeap$")
		cmd.Env = append(os.Environ(), "SCHEMA_NOT_IN_HEAP=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}

	d := NewDecoder()
	for range 3 {
		outside = notInHeap{}
		if err := d.Decode(&outside, map[string][]string{"a": {"5"}, "b": {"text"}, "l": {"1", "2"}, "t.N": {"3"}}); err != nil || outside.A != 5 || len(outside.L) != 2 || outside.T.N != 3 {
			t.Errorf("Decode: got %d %q %d %d and error %v", outside.A, outside.B, outside.L, outside.T.N, err)
		}
		outside = notInHeap{}
		if err := d.DecodeValues(&outside, []string{"a", "b"}, []string{"6", "more"}); err != nil || outside.A != 6 || outside.B != "more" || outside.D != 7 {
			t.Errorf("DecodeValues: got %d %q %d and error %v", outside.A, outside.B, outside.D, err)
		}
		if err := d.Decode((*notInHeap)(nil), nil); err == nil {
			t.Error("Decode took a nil pointer")
		}
	}

	outsideNested.A, outsideNested.In.B, outsideNested.Omit.B, outsideNested.Z = 1, "text", "more", 2
	plain, ofField, ofStruct := NewEncoder(), NewEncoder(), NewEncoder()
	ofField.RegisterEncoder(notInHeapPart{}, func(v reflect.Value) string {
		return strconv.FormatBool(v.Addr().UnsafePointer() == unsafe.Pointer(&outside.T))
	})
	ofStruct.RegisterEncoder(reflect.Zero(reflect.TypeFor[*notInHeap]().Elem()).Interface(), func(v reflect.Value) string { return v.Field(2).String() })
	for _, tt := range []struct {
		e    *Encoder
		src  any
		want map[string][]string // nil for an error
	}{
		{plain, &outside, map[string][]string{"a": {"6"}, "b": {"more"}, "l": {}, "d": {"7"}, "N": {"0"}}},
		{plain, struct{ In *notInHeap }{&outside}, map[string][]string{"a": {"6"}, "b": {"more"}, "l": {}, "d": {"7"}, "N": {"0"}}},
		{plain, (*notInHeap)(nil), nil},
		{plain, &outsideNested, map[string][]string{"a": {"1", "0", "0"}, "b": {"text", "more"}, "l": {}, "d": {"0", "0"}, "N": {"0", "0"}, "z": {"2"}}},
		{ofField, &outside, map[string][]string{"a": {"6"}, "b": {"more"}, "l": {}, "d": {"7"}, "t": {"true"}}},
		{ofStruct, &outsideNested, map[string][]string{"a": {"1"}, "in": {"text"}, "omit": {"more"}, "z": {"2"}}},
		{ofStruct, struct{ L []*notInHeap }{[]*notInHeap{&outsideNested.In, nil}}, map[string][]string{"L": {"text", "null"}}},
	} {
		for range 2 {
			dst := map[string][]string{}
			if err := tt.e.Encode(tt.src, dst); (err != nil) != (tt.want == nil) || err == nil && !reflect.DeepEqual(dst, tt.want) {
				t.Errorf("Encode of %T: got %q and error %v, want %q", tt.src, dst, err, tt.want)
			}
		}
	}
}

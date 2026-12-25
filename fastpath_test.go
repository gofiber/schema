package schema

import (
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// Keys served by the direct-path map must behave exactly as through the generic
// parser. They match case-insensitively, and cover flat aliases and nested
// dotted chains.
func TestDirectPathLookup(t *testing.T) {
	type Inner struct {
		Value string `schema:"value"`
	}
	type Outer struct {
		Name   string `schema:"name"`
		Nested Inner  `schema:"nested"`
	}

	for _, keys := range []struct {
		name, nested string
	}{
		{"name", "nested.value"},
		{"NAME", "NESTED.VALUE"},
		{"NaMe", "NeStEd.VaLuE"},
	} {
		var s Outer
		data := map[string][]string{
			keys.name:   {"x"},
			keys.nested: {"y"},
		}
		if err := NewDecoder().Decode(&s, data); err != nil {
			t.Fatalf("Decode(%q, %q): %v", keys.name, keys.nested, err)
		}
		if s.Name != "x" || s.Nested.Value != "y" {
			t.Fatalf("Decode(%q, %q) = %+v, want Name=x Nested.Value=y", keys.name, keys.nested, s)
		}
	}
}

// Direct-path entries exist only for statically resolvable keys. Everything
// else must keep going through the generic parser unchanged.
func TestDirectPathLookupFallbacks(t *testing.T) {
	// Keys longer than the case-fold buffer take the generic path.
	longAlias := strings.Repeat("a", maxDirectKeyLen+8)
	type Long struct {
		Field string `schema:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`
	}
	if len(longAlias) != maxDirectKeyLen+8 {
		t.Fatal("bad test setup")
	}
	var l Long
	if err := NewDecoder().Decode(&l, map[string][]string{longAlias: {"v"}}); err != nil {
		t.Fatalf("long key: %v", err)
	}
	if l.Field != "v" {
		t.Fatalf("long key decoded %+v", l)
	}

	// A bare slice-of-structs alias still needs a slice index, and the direct
	// map must not make it valid.
	type Item struct {
		Value string `schema:"value"`
	}
	type WithItems struct {
		Items []Item `schema:"items"`
	}
	var w WithItems
	err := NewDecoder().Decode(&w, map[string][]string{"items": {"x"}})
	if err == nil {
		t.Fatal("bare slice-of-structs alias must remain an invalid path")
	}
	if _, ok := err.(MultiError)["items"].(UnknownKeyError); !ok {
		t.Fatalf("want UnknownKeyError, got %v", err)
	}

	// Pointer-to-struct chains are not precomputed but must keep decoding.
	type Inner struct {
		Value string `schema:"value"`
	}
	type WithPtr struct {
		Nested *Inner `schema:"nested"`
	}
	var p WithPtr
	if err := NewDecoder().Decode(&p, map[string][]string{"NESTED.value": {"y"}}); err != nil {
		t.Fatalf("pointer chain: %v", err)
	}
	if p.Nested == nil || p.Nested.Value != "y" {
		t.Fatalf("pointer chain decoded %+v", p)
	}
}

// The native slice decode path must keep the generic path's semantics: comma
// splitting, zeroEmpty, all-or-nothing assignment, ConversionError details.
func TestNativeSliceDecode(t *testing.T) {
	type S struct {
		Tags   []string  `schema:"tags"`
		IDs    []int     `schema:"ids"`
		Scores []float64 `schema:"scores"`
		Flags  []bool    `schema:"flags"`
		Big    []int64   `schema:"big"`
		U      []uint    `schema:"u"`
		U64    []uint64  `schema:"u64"`
	}

	var s S
	data := map[string][]string{
		"tags":   {"a", "b,c", ""}, // strings never split on commas
		"ids":    {"1,2", "3"},
		"scores": {"1.5", "2.5"},
		"flags":  {"true", "on"},
		"big":    {"9007199254740993"},
		"u":      {"7"},
		"u64":    {"18446744073709551615"},
	}
	if err := NewDecoder().Decode(&s, data); err != nil {
		t.Fatal(err)
	}
	want := S{
		Tags:   []string{"a", "b,c"},
		IDs:    []int{1, 2, 3},
		Scores: []float64{1.5, 2.5},
		Flags:  []bool{true, true},
		Big:    []int64{9007199254740993},
		U:      []uint{7},
		U64:    []uint64{18446744073709551615},
	}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("got %+v, want %+v", s, want)
	}

	// zeroEmpty appends zero values for empty items.
	var z S
	d := NewDecoder()
	d.ZeroEmpty(true)
	if err := d.Decode(&z, map[string][]string{"ids": {"1,,2", ""}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(z.IDs, []int{1, 0, 2, 0}) {
		t.Fatalf("zeroEmpty got %v", z.IDs)
	}

	// A parse failure must leave the field untouched and carry the value's
	// index in the ConversionError.
	pre := S{IDs: []int{42}}
	err := NewDecoder().Decode(&pre, map[string][]string{"ids": {"1", "oops"}})
	if err == nil {
		t.Fatal("want conversion error")
	}
	convErr, ok := err.(MultiError)["ids"].(ConversionError)
	if !ok {
		t.Fatalf("want ConversionError, got %v", err)
	}
	if convErr.Index != 1 {
		t.Fatalf("want Index=1, got %d", convErr.Index)
	}
	if !reflect.DeepEqual(pre.IDs, []int{42}) {
		t.Fatalf("field must stay untouched on error, got %v", pre.IDs)
	}
}

// Named slice types decode through a native slice of their kind, as unnamed
// ones do. The semantics must match exactly.
func TestGenericSliceNamedTypes(t *testing.T) {
	type IDs []int
	type Tags []string
	type S struct {
		IDs  IDs  `schema:"ids"`
		Tags Tags `schema:"tags"`
	}

	var s S
	data := map[string][]string{
		"ids":  {"1,2", "3"},
		"tags": {"a", "b,c"},
	}
	if err := NewDecoder().Decode(&s, data); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.IDs, IDs{1, 2, 3}) || !reflect.DeepEqual(s.Tags, Tags{"a", "b,c"}) {
		t.Fatalf("got %+v", s)
	}

	// zeroEmpty fills zero slots, and without it empties are dropped.
	var z S
	d := NewDecoder()
	d.ZeroEmpty(true)
	if err := d.Decode(&z, map[string][]string{"ids": {"1,,2", ""}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(z.IDs, IDs{1, 0, 2, 0}) {
		t.Fatalf("zeroEmpty got %v", z.IDs)
	}
	var trunc S
	if err := NewDecoder().Decode(&trunc, map[string][]string{"ids": {"1,,2", ""}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(trunc.IDs, IDs{1, 2}) {
		t.Fatalf("truncation got %v", trunc.IDs)
	}

	// Parse failures, both inside a comma list and as a plain value.
	for _, bad := range []string{"1,x", "x"} {
		var b S
		err := NewDecoder().Decode(&b, map[string][]string{"ids": {bad}})
		if _, ok := err.(MultiError)["ids"].(ConversionError); !ok {
			t.Fatalf("value %q: want ConversionError, got %v", bad, err)
		}
	}
}

type (
	namedBool    bool
	namedInt     int
	namedInt8    int8
	namedInt16   int16
	namedInt32   int32
	namedInt64   int64
	namedUint    uint
	namedUint8   uint8
	namedUint16  uint16
	namedUint32  uint32
	namedUint64  uint64
	namedFloat32 float32
	namedFloat64 float64
	namedString  string
	namedInts    []namedInt8
)

// nativeKinds has a slice and a scalar field of every builtin kind, unnamed and
// named. Each decodes through a native slice or in place, by its kind.
type nativeKinds struct {
	Bools    []bool         `schema:"bools"`
	Ints     []int          `schema:"ints"`
	Int8s    []int8         `schema:"int8s"`
	Int16s   []int16        `schema:"int16s"`
	Int32s   []int32        `schema:"int32s"`
	Int64s   []int64        `schema:"int64s"`
	Uints    []uint         `schema:"uints"`
	Uint8s   []uint8        `schema:"uint8s"`
	Uint16s  []uint16       `schema:"uint16s"`
	Uint32s  []uint32       `schema:"uint32s"`
	Uint64s  []uint64       `schema:"uint64s"`
	Float32s []float32      `schema:"float32s"`
	Float64s []float64      `schema:"float64s"`
	Strings  []string       `schema:"strings"`
	NBools   []namedBool    `schema:"nbools"`
	NInt8s   namedInts      `schema:"nint8s"`
	NInt16s  []namedInt16   `schema:"nint16s"`
	NInt32s  []namedInt32   `schema:"nint32s"`
	NUint8s  []namedUint8   `schema:"nuint8s"`
	NUint32s []namedUint32  `schema:"nuint32s"`
	NF32s    []namedFloat32 `schema:"nf32s"`
	NStrings []namedString  `schema:"nstrings"`

	Bool    namedBool    `schema:"bool"`
	Int     namedInt     `schema:"int"`
	Int8    namedInt8    `schema:"int8"`
	Int16   namedInt16   `schema:"int16"`
	Int32   namedInt32   `schema:"int32"`
	Int64   namedInt64   `schema:"int64"`
	Uint    namedUint    `schema:"uint"`
	Uint8   namedUint8   `schema:"uint8"`
	Uint16  namedUint16  `schema:"uint16"`
	Uint32  namedUint32  `schema:"uint32"`
	Uint64  namedUint64  `schema:"uint64"`
	Float32 namedFloat32 `schema:"float32"`
	Float64 namedFloat64 `schema:"float64"`
	String  namedString  `schema:"string"`
	F32     float32      `schema:"f32"`
	U8      uint8        `schema:"u8"`
	I16     int16        `schema:"i16"`
}

var nativeKindsValues = map[string][]string{
	"bools": {"true", "on,false"}, "ints": {"-1,2"}, "int8s": {"-128", "127"}, "int16s": {"-32768,32767"},
	"int32s": {"-2147483648", "2147483647"}, "int64s": {"-9223372036854775808"}, "uints": {"0,7"},
	"uint8s": {"255", "0"}, "uint16s": {"65535"}, "uint32s": {"4294967295,1"}, "uint64s": {"18446744073709551615"},
	"float32s": {"1.5,-2.25"}, "float64s": {"0.1"}, "strings": {"a,b", "c"},
	"nbools": {"on"}, "nint8s": {"-1,1"}, "nint16s": {"300"}, "nint32s": {"-5,6"}, "nuint8s": {"9"},
	"nuint32s": {"10,11"}, "nf32s": {"3.5"}, "nstrings": {"x,y", "z"},
	"bool": {"on"}, "int": {"-42"}, "int8": {"-8"}, "int16": {"16"}, "int32": {"-32"}, "int64": {"64"},
	"uint": {"1"}, "uint8": {"8"}, "uint16": {"16"}, "uint32": {"32"}, "uint64": {"64"}, "float32": {"1.1"},
	"float64": {"6.4"}, "string": {"s"}, "f32": {"-0.5"}, "u8": {"200"}, "i16": {"-300"},
}

var nativeKindsWant = nativeKinds{
	Bools: []bool{true, true, false}, Ints: []int{-1, 2}, Int8s: []int8{-128, 127}, Int16s: []int16{-32768, 32767},
	Int32s: []int32{-2147483648, 2147483647}, Int64s: []int64{-9223372036854775808}, Uints: []uint{0, 7},
	Uint8s: []uint8{255, 0}, Uint16s: []uint16{65535}, Uint32s: []uint32{4294967295, 1},
	Uint64s: []uint64{18446744073709551615}, Float32s: []float32{1.5, -2.25}, Float64s: []float64{0.1},
	Strings: []string{"a,b", "c"}, NBools: []namedBool{true}, NInt8s: namedInts{-1, 1}, NInt16s: []namedInt16{300},
	NInt32s: []namedInt32{-5, 6}, NUint8s: []namedUint8{9}, NUint32s: []namedUint32{10, 11},
	NF32s: []namedFloat32{3.5}, NStrings: []namedString{"x,y", "z"},
	Bool: true, Int: -42, Int8: -8, Int16: 16, Int32: -32, Int64: 64, Uint: 1, Uint8: 8, Uint16: 16, Uint32: 32,
	Uint64: 64, Float32: 1.1, Float64: 6.4, String: "s", F32: -0.5, U8: 200, I16: -300,
}

// Every builtin kind decodes, as a slice element and as a field of its own,
// unnamed or named, whether the struct is the destination or a slice element.
func TestNativeKinds(t *testing.T) {
	t.Parallel()

	var got nativeKinds
	if err := NewDecoder().Decode(&got, nativeKindsValues); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, nativeKindsWant) {
		t.Fatalf("got %+v\nwant %+v", got, nativeKindsWant)
	}
	var keys, values []string
	for key, vals := range nativeKindsValues {
		for _, v := range vals {
			keys, values = append(keys, "items.1."+key), append(values, v)
		}
	}
	var nested struct {
		Items []nativeKinds `schema:"items"`
	}
	if err := NewDecoder().DecodeValues(&nested, keys, values); err != nil {
		t.Fatal(err)
	}
	if len(nested.Items) != 2 || !reflect.DeepEqual(nested.Items[1], nativeKindsWant) || !reflect.DeepEqual(nested.Items[0], nativeKinds{}) {
		t.Fatalf("got %+v", nested.Items)
	}
}

// A value of a builtin kind that does not parse names the field's own type,
// named or not, and leaves the field as it was.
func TestNativeKindsConversionErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		key, value string
		typ        reflect.Type
		index      int
	}{
		{"int8s", "128", reflect.TypeFor[int8](), 0},
		{"nint8s", "1,x", reflect.TypeFor[namedInt8](), 0},
		{"nint16s", "1", reflect.TypeFor[namedInt16](), -2}, // the second value fails
		{"nuint32s", "-1", reflect.TypeFor[namedUint32](), 0},
		{"nf32s", "1e40", reflect.TypeFor[namedFloat32](), 0},
		{"int8", "-129", reflect.TypeFor[namedInt8](), -1},
		{"uint8", "256", reflect.TypeFor[namedUint8](), -1},
		{"float32", "x", reflect.TypeFor[namedFloat32](), -1},
		{"bool", "yes", reflect.TypeFor[namedBool](), -1},
		{"u8", "-1", reflect.TypeFor[uint8](), -1},
		{"i16", "40000", reflect.TypeFor[int16](), -1},
	} {
		values := []string{tc.value}
		index := tc.index
		if index == -2 {
			values, index = []string{tc.value, "oops"}, 1
		}
		before := nativeKindsWant
		got := before
		err := NewDecoder().Decode(&got, map[string][]string{tc.key: values})
		var conv ConversionError
		if multi, ok := err.(MultiError); !ok || !errors.As(multi[tc.key], &conv) {
			t.Fatalf("%s=%v: want a ConversionError, got %v", tc.key, values, err)
		}
		if conv.Type != tc.typ || conv.Index != index || conv.Key != tc.key {
			t.Fatalf("%s=%v: got %+v, want type %v index %d", tc.key, values, conv, tc.typ, index)
		}
		if !reflect.DeepEqual(got, before) {
			t.Fatalf("%s=%v: the destination changed to %+v", tc.key, values, got)
		}
	}
}

// The native decoders take the builtin kinds only, which is all their callers
// hand them. A scalar of another kind is not stored, and a slice of one is
// refused, as nothing converts it.
func TestNativeDecodersRefuseOtherKinds(t *testing.T) {
	t.Parallel()

	c := complex64(2)
	if setScalar(unsafe.Pointer(&c), reflect.Complex64, "1") || c != 2 {
		t.Fatalf("setScalar took a complex64: %v", c)
	}
	var s struct {
		C []complex64
	}
	v := reflect.ValueOf(&s).Elem().Field(0)
	err := NewDecoder().decodeBuiltinSlice(v, v.Type(), "c", []string{"1"}, &growTracker{})
	var notFound converterNotFoundError
	if !errors.As(err, &notFound) || notFound.Type != reflect.TypeFor[complex64]() || s.C != nil {
		t.Fatalf("got %v, %v", err, s.C)
	}
}

// A scalar is set in place only where reflect would set it, so never in an
// unexported field. The exported fields of an unexported embedded struct are
// set as before, and a key that sets a defaulted field to its zero value keeps
// it.
func TestScalarInPlaceSettable(t *testing.T) {
	t.Parallel()

	type inner struct {
		Shown string `schema:"shown"`
	}
	type target struct {
		inner
		hidden string
		Page   int `schema:"page,default:3"`
		Size   int `schema:"size,default:20"`
	}
	var got target
	err := NewDecoder().DecodeValues(&got, []string{"hidden", "shown", "page"}, []string{"x", "y", "0"})
	if err != nil || got.hidden != "" || got.Shown != "y" || got.Page != 0 || got.Size != 20 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// Fields the fast scalar path skips (pointers) keep their generic behavior.
func TestGenericScalarFallbacks(t *testing.T) {
	type S struct {
		N *int `schema:"n"`
	}

	// Empty value + ZeroEmpty on a pointer field takes the generic zeroing.
	d := NewDecoder()
	d.ZeroEmpty(true)
	var s S
	if err := d.Decode(&s, map[string][]string{"n": {""}}); err != nil {
		t.Fatal(err)
	}
	if s.N == nil || *s.N != 0 {
		t.Fatalf("want zeroed *int, got %+v", s.N)
	}
}

// Encoding into a fresh dst must handle every appendValue branch. Duplicate
// aliases append to a scratch-backed entry, strings of the caller's and long
// formatter output bypass the shared scratch, and short numeric values use it.
func TestEncodeDuplicateAliasFreshDst(t *testing.T) {
	type S struct {
		A int     `schema:"k"`
		B int     `schema:"k"`
		C string  `schema:"c"`
		L float64 `schema:"l"`
	}
	dst := map[string][]string{}
	// 1e300 in 'f' format is far longer than maxScratchValueLen.
	if err := NewEncoder().Encode(S{A: 1, B: 2, C: "3", L: 1e300}, dst); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dst["k"], []string{"1", "2"}) || !reflect.DeepEqual(dst["c"], []string{"3"}) {
		t.Fatalf("got %v", dst)
	}
	if len(dst["l"]) != 1 || len(dst["l"][0]) <= maxScratchValueLen {
		t.Fatalf("long value got %v", dst["l"])
	}
}

type sliceHeavyStruct struct {
	Tags   []string  `schema:"tags"`
	IDs    []int     `schema:"ids"`
	Scores []float64 `schema:"scores"`
	Flags  []bool    `schema:"flags"`
}

func BenchmarkSliceHeavyDecode(b *testing.B) {
	data := map[string][]string{
		"tags":   {"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta", "iota", "kappa", "lambda", "mu", "nu", "xi", "omicron", "pi"},
		"ids":    {"1,2,3,4,5,6,7,8", "9,10,11,12,13,14,15,16"},
		"scores": {"1.5", "2.5", "3.5", "4.5", "5.5", "6.5", "7.5", "8.5"},
		"flags":  {"true", "false", "true", "false", "true", "false", "true", "false"},
	}
	decoder := NewDecoder()
	s := &sliceHeavyStruct{}
	b.ReportAllocs()
	for b.Loop() {
		if err := decoder.Decode(s, data); err != nil {
			b.Fatal(err)
		}
	}
}

type fan0 struct {
	V string `schema:"v"`
}
type fan1 struct {
	A fan0 `schema:"a"`
	B fan0 `schema:"b"`
}
type fan2 struct {
	A fan1 `schema:"a"`
	B fan1 `schema:"b"`
}
type fan3 struct {
	A fan2 `schema:"a"`
	B fan2 `schema:"b"`
}
type fan4 struct {
	A fan3 `schema:"a"`
	B fan3 `schema:"b"`
}
type fan5 struct {
	A fan4 `schema:"a"`
	B fan4 `schema:"b"`
}
type fan6 struct {
	A fan5 `schema:"a"`
	B fan5 `schema:"b"`
}
type fan7 struct {
	A fan6 `schema:"a"`
	B fan6 `schema:"b"`
}
type fan8 struct {
	A fan7 `schema:"a"`
	B fan7 `schema:"b"`
}
type fan9 struct {
	A fan8 `schema:"a"`
	B fan8 `schema:"b"`
}
type fan10 struct {
	A fan9 `schema:"a"`
	B fan9 `schema:"b"`
}
type fan11 struct {
	A fan10 `schema:"a"`
	B fan10 `schema:"b"`
}

// Deep fan-out nesting has exponentially many dotted paths. The direct map must
// stay capped so that the first Decode neither stalls nor retains huge maps.
// Depth stays at 11 (2048 paths, 4x the cap), because deeper trees blow up the
// Go 1.27 compiler, which flattens every leaf into a single generated equality
// func.
func TestDirectPathsCappedForDeepFanout(t *testing.T) {
	d := NewDecoder()
	var s fan11
	deepKey := strings.Repeat("a.", 6) + strings.Repeat("b.", 5) + "v"
	data := map[string][]string{deepKey: {"deep"}}
	done := make(chan error, 1)
	go func() { done <- d.Decode(&s, data) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Decode stalled: direct-path precomputation not capped")
	}
	if s.A.A.A.A.A.A.B.B.B.B.B.V != "deep" {
		t.Fatal("deep key not decoded")
	}
	info := d.cache.get(reflect.TypeOf(s))
	if len(info.direct) > maxDirectPaths+2 {
		t.Fatalf("direct map has %d entries, want <= %d", len(info.direct), maxDirectPaths+2)
	}
}

// Unlike the other encode benchmarks, this one encodes into a fresh map each
// iteration, matching how callers build url.Values per request.
func BenchmarkEncodeFreshDst(b *testing.B) {
	type S struct {
		A string  `schema:"a"`
		B int     `schema:"b"`
		C bool    `schema:"c"`
		D float64 `schema:"d"`
		E []int   `schema:"e"`
		F string  `schema:"f,omitempty"`
	}
	s := S{A: "abc", B: 123, C: true, D: 3.14, E: []int{1, 2, 3}}
	enc := NewEncoder()
	b.ReportAllocs()
	for b.Loop() {
		vals := make(map[string][]string, 8)
		if err := enc.Encode(&s, vals); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMixedCaseKeyDecode(b *testing.B) {
	type S struct {
		FirstName string `schema:"firstName"`
		LastName  string `schema:"lastName"`
		Age       int    `schema:"age"`
	}
	data := map[string][]string{
		"FirstName": {"Grace"},
		"LASTNAME":  {"Hopper"},
		"age":       {"85"},
	}
	decoder := NewDecoder()
	s := &S{}
	for b.Loop() {
		if err := decoder.Decode(s, data); err != nil {
			b.Fatal(err)
		}
	}
}

// numbersOf has the type T in each place that a number can fill.
type numbersOf[T any] struct {
	V  T            `schema:"v"`
	P  *T           `schema:"p"`
	L  []T          `schema:"l"`
	PL []*T         `schema:"pl"`
	M  map[string]T `schema:"m"`
}

// Numbers of every kind come out as strconv parses them, up to the limits of their type and no
// further. Lists of integers are read in one pass if they hold what most do. Whatever else is in
// one, it comes out as if each item were parsed alone.
func TestNumbersAsStrconvParsesThem(t *testing.T) {
	t.Parallel()

	checkNumbers[int](t)
	checkNumbers[int8](t)
	checkNumbers[int16](t)
	checkNumbers[int32](t)
	checkNumbers[int64](t)
	checkNumbers[uint](t)
	checkNumbers[uint8](t)
	checkNumbers[uint16](t)
	checkNumbers[uint32](t)
	checkNumbers[uint64](t)
	checkNumbers[float32](t)
	checkNumbers[float64](t)
}

func checkNumbers[T any](t *testing.T) {
	t.Helper()

	typ := reflect.TypeFor[T]()
	parse := func(text string) (n T, ok bool) {
		v, err := reflect.ValueOf(&n).Elem(), error(nil)
		switch {
		case v.CanInt():
			var i int64
			i, err = strconv.ParseInt(text, 10, typ.Bits())
			v.SetInt(i)
		case v.CanUint():
			var u uint64
			u, err = strconv.ParseUint(text, 10, typ.Bits())
			v.SetUint(u)
		default:
			var f float64
			f, err = strconv.ParseFloat(text, typ.Bits())
			v.SetFloat(f)
		}
		return n, err == nil
	}
	plain := strings.Fields("0 7 42 -7 007 100 -0")
	odd := append(strings.Fields("+7 - --7 7- x 1: /1 1.5 000000000000000007 0000000000000000007 999999999999999999 -999999999999999999 18446744073709551616 184467440737095516160000000000000000007 3.4028235e38 3.5e38 -1e-45 1.7976931348623157e308 1.8e308 5e-324 -1e309"), "- 7", " 7")
	for bits := 7; bits <= 64; bits++ { // the numbers around each limit
		if limit := uint64(1)<<(bits-1) - 1 + uint64(1)<<(bits-1); bits%8 == 0 || bits%8 == 7 {
			odd = append(odd, strconv.FormatUint(limit, 10), "-"+strconv.FormatUint(limit, 10))
			if limit < math.MaxUint64 {
				odd = append(odd, strconv.FormatUint(limit+1, 10), "-"+strconv.FormatUint(limit+1, 10), "-"+strconv.FormatUint(limit+2, 10))
			}
		}
	}
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - the same numbers each time
	item := func() string {
		if r.IntN(10) == 0 {
			return odd[r.IntN(len(odd))]
		}
		return plain[r.IntN(len(plain))]
	}
	for range 1000 {
		zeroEmpty, one := r.IntN(2) == 0, item()
		want, wantErrs := numbersOf[T]{P: new(T), L: []T{}}, MultiError{}
		if n, ok := parse(one); ok {
			want.V, want.P, want.PL, want.M = n, &n, []*T{&n, &n}, map[string]T{"k": n}
		} else {
			for key, index := range map[string]int{"v": -1, "p": -1, "m.k": -1, "pl": 0} {
				wantErrs[key] = ConversionError{Key: key, Type: typ, Index: index}
			}
		}
		lists, room := make([]string, 1+r.IntN(4)), 0
		for i := range lists {
			items := make([]string, 1+r.IntN(4))
			for j := range items {
				if room++; r.IntN(20) == 0 {
					if zeroEmpty {
						want.L = append(want.L, *new(T))
					}
					continue
				}
				items[j] = item()
				n, ok := parse(items[j])
				if want.L = append(want.L, n); !ok && wantErrs["l"] == nil {
					wantErrs["l"] = ConversionError{Key: "l", Type: typ, Index: i}
				}
			}
			lists[i] = strings.Join(items, ",")
		}
		var wantErr error
		if len(wantErrs) > 0 {
			wantErr = wantErrs
		}
		if wantErrs["l"] != nil {
			want.L = nil
		}
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		var got numbersOf[T]
		err := d.Decode(&got, map[string][]string{"v": {one}, "p": {one}, "pl": {one, one}, "m.k": {one}, "l": lists})
		if !reflect.DeepEqual(err, wantErr) || !reflect.DeepEqual(got, want) {
			t.Fatalf("%v from %q and %q: got %+v and error %v, want %+v and error %v", typ, one, lists, got, err, want, wantErr)
		}
		if len(want.L) > 0 && cap(got.L) != room {
			t.Fatalf("%v from %q: got room for %d, want %d", typ, lists, cap(got.L), room)
		}
		if spare := reflect.ValueOf(got.L[len(got.L):cap(got.L)]); spare.Len() > 0 && !spare.Index(spare.Len()-1).IsZero() {
			t.Fatalf("%v from %q: the room to spare holds %v", typ, lists, spare)
		}
	}
}

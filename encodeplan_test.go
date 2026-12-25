package schema

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/gofiber/utils/v2"
)

// plainEncoder does what an Encoder with these encoders does by reflection alone, one value
// after the other.
type plainEncoder map[reflect.Type]encoderFunc

func (e plainEncoder) encode(v reflect.Value, dst map[string][]string) {
	for i := range v.NumField() {
		f := v.Field(i)
		name, opts := fieldAlias(v.Type().Field(i), "schema")
		if name == "-" {
			continue
		}
		inner, taken := f, e[f.Type()] != nil
		if f.Kind() == reflect.Pointer && !taken {
			inner = f.Elem()
			// The encoder of a struct takes a pointer to it, but not one that is hidden.
			taken = !f.IsNil() && f.CanInterface() && e[inner.Type()] != nil
		}
		switch {
		case inner.Kind() == reflect.Struct && !taken:
			e.encode(inner, dst)
		case opts.Contains("omitempty") && isZero(f):
		case f.Kind() == reflect.Slice && e[f.Type()] == nil:
			dst[name] = make([]string, f.Len())
			for j := range dst[name] {
				dst[name][j] = e.text(f.Index(j))
			}
		default:
			dst[name] = append(dst[name], e.text(f))
		}
	}
}

func (e plainEncoder) text(v reflect.Value) string {
	if enc := e[v.Type()]; enc != nil {
		return enc(v)
	}
	switch {
	case v.Kind() == reflect.Pointer && v.IsNil():
		return "null"
	case v.Kind() == reflect.Pointer:
		return e.text(v.Elem())
	case v.Kind() == reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case v.CanInt():
		return strconv.FormatInt(v.Int(), 10)
	case v.CanUint():
		return strconv.FormatUint(v.Uint(), 10)
	case v.CanFloat():
		return strconv.FormatFloat(v.Float(), 'f', encFloatPrec, v.Type().Bits())
	}
	return v.String()
}

// The types that encoders registers something for.
type (
	encodedNumber  int32
	encodedStruct  struct{ N int }
	encodedPointer struct{ N *int } // which an interface holds itself
	encodedRef     *encodedState    // the encoder takes the pointer, also if it is nil
	encodedState   int
	// span is empty if it has no end, whatever else it holds. Only structs are asked whether
	// they are empty, and not spanList.
	span           struct{ from, to int } //nolint:unused // fillRandom sets both
	spanList       []int
	unencoded      chan int // is behind nil pointers only, which need no encoder
	encodedNothing struct { // has nil for an encoder
		Number encodedNumber
		Struct encodedStruct `schema:",omitempty"`
	}
)

func (s span) IsZero() bool   { return s.to == 0 }
func (spanList) IsZero() bool { return true }

// sight is what an encoder can tell of a value that it is given, besides what that holds.
type sight struct {
	typ                  reflect.Type
	at                   unsafe.Pointer // nil if it cannot be addressed
	canSet, canInterface bool
}

// encoders returns an Encoder and a plainEncoder with the same encoders, which add to seen
// what they are given.
func encoders() (e *Encoder, plain plainEncoder, seen *[]sight) {
	e, plain, seen = NewEncoder(), plainEncoder{}, new([]sight)
	for _, value := range []any{encodedNumber(0), encodedStruct{}, encodedPointer{}, encodedRef(nil), span{}, spanList{}, [2]int{}} {
		enc := func(v reflect.Value) string {
			one := sight{typ: v.Type(), canSet: v.CanSet(), canInterface: v.CanInterface()}
			if v.CanAddr() {
				one.at = v.Addr().UnsafePointer()
			}
			*seen = append(*seen, one)
			return fmt.Sprintf("%v %v", v.Type(), v)
		}
		e.RegisterEncoder(value, enc)
		plain[reflect.TypeOf(value)] = enc
	}
	e.RegisterEncoder(encodedNothing{}, nil)
	return e, plain, seen
}

// encodeAlike encodes src by e and by plain, twice into maps with the keys of before, and
// compares the maps and what the encoders were given.
func encodeAlike(t *testing.T, e *Encoder, plain plainEncoder, seen *[]sight, src any, before ...string) {
	t.Helper()

	got, want := map[string][]string{}, map[string][]string{}
	for _, key := range before {
		got[key], want[key] = []string{"before"}, []string{"before"}
	}
	for range 2 {
		*seen = nil
		plain.encode(reflect.Indirect(reflect.ValueOf(src)), want)
		wantSeen := *seen
		*seen = nil
		if err := e.Encode(src, got); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%T with %q: got\n%q and error %v, want\n%q", src, before, got, err, want)
		}
		if !slices.Equal(*seen, wantSeen) {
			t.Fatalf("%T: the encoders are given\n%+v, want\n%+v", src, *seen, wantSeen)
		}
		// No entry has room that reaches into another.
		for key := range got {
			got[key], want[key] = append(got[key], "more"), append(want[key], "more")
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%T after an append to each entry: got\n%q, want\n%q", src, got, want)
		}
	}
}

// randomStruct returns a type of fields that an Encoder can encode, with encoders if custom is
// set. Some are structs of the same sort or pointers to such, and some unexported. One in twice
// names is that of a field shortly before. *n counts the fields.
func randomStruct(r *rand.Rand, depth, twice int, custom bool, n *int) reflect.Type {
	leaves := []reflect.Type{
		reflect.TypeFor[int](), reflect.TypeFor[int](), reflect.TypeFor[string](), reflect.TypeFor[string](), reflect.TypeFor[int8](), reflect.TypeFor[int16](), reflect.TypeFor[time.Duration](), reflect.TypeFor[uint](), reflect.TypeFor[uint8](),
		reflect.TypeFor[uint32](), reflect.TypeFor[float32](), reflect.TypeFor[float64](), reflect.TypeFor[bool](), reflect.TypeFor[string](), reflect.TypeFor[encodedNumber](),
		reflect.TypeFor[encodedStruct](), reflect.TypeFor[encodedPointer](), reflect.TypeFor[encodedRef](), reflect.TypeFor[span](), reflect.TypeFor[encodedNothing](),
	}
	if custom {
		leaves = append(leaves, reflect.TypeFor[spanList](), reflect.TypeFor[[2]int]())
	}
	fields := make([]reflect.StructField, 1+r.IntN(6))
	for i := range fields {
		typ, k := leaves[r.IntN(len(leaves))], r.IntN(16)
		listed := typ.Kind() != reflect.Struct || custom && typ != reflect.TypeFor[encodedNothing]()
		switch {
		case depth > 0 && r.IntN(3) == 0:
			if typ = randomStruct(r, depth-1, twice, custom, n); r.IntN(2) == 0 {
				typ = reflect.PointerTo(typ)
			}
		case k < 3:
			typ = reflect.PointerTo(typ)
		case k == 3 && listed:
			typ = reflect.SliceOf(reflect.PointerTo(typ))
		case k < 7 && listed:
			typ = reflect.SliceOf(typ)
		case k == 7 && listed:
			typ = reflect.PointerTo(reflect.PointerTo(typ))
		case k == 8:
			typ = reflect.TypeFor[*unencoded]()
		case k == 9:
			typ = reflect.TypeFor[[]*unencoded]()
		}
		*n++
		name := "k" + strconv.Itoa(*n)
		if k := r.IntN(8 * twice); k == 0 {
			name = "N" // as in the structs with an encoder
		} else if k < 8 {
			name = "k" + strconv.Itoa(max(1, *n-1-r.IntN(3)))
		}
		if r.IntN(3) == 0 {
			name += ",omitempty"
		}
		fields[i] = reflect.StructField{Name: "F" + strconv.Itoa(*n), Type: typ, Tag: reflect.StructTag(`schema:"` + name + `"`)}
		if r.IntN(12) == 0 {
			fields[i].Name, fields[i].PkgPath = "f"+strconv.Itoa(*n), "github.com/gofiber/schema"
		}
	}
	return reflect.StructOf(fields)
}

// Structs that random ones are not like.
type (
	encodedBase struct {
		ID   encodedNumber   `schema:"id"`
		Refs []encodedStruct `schema:"refs"`
		Main *encodedStruct  `schema:"main"`
		In   struct {
			N encodedNumber   `schema:"n"`
			S []encodedNumber `schema:"s,omitempty"`
		}
		More *encodedMore
		own  encodedNumber `schema:"own"`
	}
	encodedMore struct {
		encodedFlat
		Next *encodedMore `schema:"next"`
	}
	// encodedFlat has no pointer to a struct, so that the plan of one that holds it takes it in.
	encodedFlat struct {
		Ptr **encodedNumber  `schema:"ptr"`
		S   encodedStruct    `schema:"more"`
		L   []*encodedNumber `schema:"list"`
		own []encodedStruct  `schema:"ownList"`
	}
	EncodedShown struct {
		C encodedNumber  `schema:"c"`
		P *encodedStruct `schema:"p"`
	}
	encodedOdd struct {
		encodedBase
		*encodedMore
		EncodedShown
		Name string       `schema:"name"`
		kept encodedBase  `schema:"kept"`
		ptr  *encodedMore `schema:"keptPtr"`
		Last encodedBase  `schema:"last"`
		List spanList     `schema:"spans,omitempty"`
		Pair [2]int       `schema:"pair,omitempty"`
	}
	// encodedNone has fields that need no encoder, as they are nil or empty, and one for which
	// it takes a while to tell that there is none.
	encodedNone struct {
		A     int            `schema:"a"`
		None  *[]int         `schema:"none"`
		Nones []*map[int]int `schema:"nones"`
		Not   *[]int         `schema:"not,omitempty"`
		Nots  []*[]int       `schema:"nots,omitempty"`
		Empty []*unencoded   `schema:"empty"`
		Ptrs  []*int         `schema:"ptrs"`
		Self  selfPointer    `schema:"self"`
		Selfs []thisPointer  `schema:"selfs"`
		Round **otherPointer `schema:"round"`
		B     int            `schema:"b"`
	}
	// These lead to themselves alone.
	selfPointer  *selfPointer
	thisPointer  *otherPointer
	otherPointer *thisPointer
	// pairOf holds two of what it is for, so that few levels of it are many structs.
	pairOf[T any] struct{ A, B T }
	tuple[T any]  = pairOf[pairOf[pairOf[pairOf[pairOf[T]]]]] // of 32
)

// However the fields of a struct are nested and named, and whatever is in the map before,
// Encode does the same as it would field by field. The encoders cannot tell a difference
// either.
func TestEncodeAsFieldByField(t *testing.T) {
	t.Parallel()

	r := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // G404 - test data
	for round := range 300 {         // many more types would fill the store that all tests use
		e, plain, seen := encoders()
		if round%2 == 0 {
			e, plain = NewEncoder(), plainEncoder{}
		}
		n := 0
		typ := randomStruct(r, 3, []int{3, 1000}[r.IntN(2)], round%2 != 0, &n)
		for range 6 {
			src := reflect.New(typ)
			fillRandom(r, src.Elem(), 4, nil)
			var before []string
			for range r.IntN(3) * r.IntN(6) {
				before = append(before, "k"+strconv.Itoa(1+r.IntN(4*n))) // sometimes one of the struct's
			}
			encodeAlike(t, e, plain, seen, src.Interface(), before...)
			encodeAlike(t, e, plain, seen, src.Elem().Interface(), before...)
		}
	}

	number, one := encodedNumber(5), encodedStruct{6}
	at := &number
	more := &encodedMore{encodedFlat{&at, encodedStruct{10}, []*encodedNumber{nil, at}, []encodedStruct{{11}}}, nil}
	base := encodedBase{ID: 1, Refs: []encodedStruct{{2}, {3}}, Main: &one, More: more, own: 4}
	base.In.N, base.In.S = 7, []encodedNumber{8, 9}
	odd := encodedOdd{encodedBase: base, encodedMore: more, EncodedShown: EncodedShown{12, &one}, Name: "x", kept: base, ptr: more, Last: base, Pair: [2]int{0, 1}}
	e, plain, seen := encoders()
	for _, src := range []any{
		&odd, odd, struct{ In encodedOdd }{odd}, &struct{ In encodedOdd }{odd}, struct{ in encodedOdd }{odd}, &struct{ in encodedOdd }{odd},
		struct{ In *encodedOdd }{&odd}, struct{ in *encodedOdd }{&odd}, &struct{ in *encodedOdd }{&odd}, encodedOdd{}, &encodedOdd{},
	} {
		encodeAlike(t, e, plain, seen, src)
	}
	deep, wide, numbers := reflect.TypeFor[struct{ End encodedNumber }](), []reflect.StructField(nil), struct {
		N []int64
		F []float64
	}{}
	for i := range maxNested + 10 {
		deep = reflect.StructOf([]reflect.StructField{{Name: "N" + strconv.Itoa(i), Type: reflect.TypeFor[int]()}, {Name: "In" + strconv.Itoa(i), Type: deep}})
		if i < maxFewKeys+2 { // the last repeats the first name, after more than a keySet searches one by one
			wide = append(wide, reflect.StructField{Name: "F" + strconv.Itoa(i), Type: reflect.TypeFor[int](), Tag: reflect.StructTag(`schema:"` + strconv.Itoa(i%(maxFewKeys+1)) + `"`)})
		}
		numbers.N, numbers.F = append(numbers.N, 1<<(i%63)), append(numbers.F, math.Pow(10, float64(3*i%600-300)))
	}
	many := struct { // 32,768 structs without a key
		P *tuple[tuple[tuple[struct{}]]]
	}{}
	for _, src := range []any{
		numbers, encodedNone{Nones: make([]*map[int]int, 2), Selfs: make([]thisPointer, 1)}, &encodedNone{}, many,
		reflect.New(deep).Interface(), reflect.New(reflect.StructOf(wide)).Interface(), new(tuple[tuple[encodedStruct]]), tuple[tuple[struct{ X int }]]{},
		struct { // each adds to what is there, of which the numbers wait for their texts
			L []int           `schema:"same"`
			P *unencoded      `schema:"same"`
			A int             `schema:"same"`
			S string          `schema:"same"`
			B float32         `schema:"same"`
			N **encodedNumber `schema:"same"`
			C int             `schema:"same"`
			D *int            `schema:"same"`
		}{L: []int{1234, 5678}, A: 1234, S: "x", B: 0.1, N: &at, C: 5678},
		// An encoder does not get what is hidden, so that these structs write the name N twice.
		struct {
			p *encodedStruct
			N int
		}{&one, 1234},
		struct {
			in struct{ P *encodedStruct }
			N  int
		}{struct{ P *encodedStruct }{&one}, 1234},
		// An interface holds a struct whose only word is a pointer as that pointer.
		struct{ P *encodedNumber }{at}, struct{ In struct{ P *encodedNumber } }{struct{ P *encodedNumber }{at}},
		struct {
			M map[string]int `schema:"-"`
			P *encodedNumber
			N struct{}
		}{P: at},
		struct {
			M map[string]int `schema:"-"`
		}{},
	} {
		encodeAlike(t, e, plain, seen, src)
		encodeAlike(t, NewEncoder(), plainEncoder{}, seen, src)
	}
}

// What a plan holds, and what of a struct needs no reflection by it.
func TestEncodePlans(t *testing.T) {
	t.Parallel()

	e, _, _ := encoders()
	manyFields, deep := e.structInfo(reflect.TypeFor[tuple[tuple[encodedStruct]]]()).fields, reflect.TypeFor[struct{ End int }]()
	for i := range 20 {
		deep = reflect.StructOf([]reflect.StructField{{Name: "N" + strconv.Itoa(i), Type: reflect.TypeFor[int]()}, {Name: "In" + strconv.Itoa(i), Type: deep}})
	}
	deepFields := NewEncoder().structInfo(deep).fields
	if len(manyFields) > 2*maxNested || cap(manyFields) > len(manyFields)+8 || len(deepFields) != 21 || cap(deepFields) > 21+8 {
		t.Errorf("the plans have %d fields with room for %d, and %d with room for %d", len(manyFields), cap(manyFields), len(deepFields), cap(deepFields))
	}
	keys := new(keySet)
	if e.config.writeEachKeyOnce(e.config.fields(reflect.TypeFor[pairOf[tuple[tuple[tuple[struct{}]]]]]()), false, keys) || keys.nested > maxNested+1 {
		t.Errorf("the plan looks into %d structs for their keys", keys.nested)
	}

	// All that is not hidden is reached by its address, and there is room for just the short
	// values. More can come if the encoder is reconfigured meanwhile.
	for _, tt := range []struct {
		src          any
		fields, room int
	}{
		{&encodedNone{}, 11, 6}, {&encodedBase{Refs: []encodedStruct{{1}}, Main: &encodedStruct{2}}, 6, 1}, {&struct{ encodedFlat }{encodedFlat{L: make([]*encodedNumber, 1)}}, 3, 0},
	} {
		v, st := reflect.ValueOf(tt.src), encodeState{fresh: true}
		plan := e.structInfo(v.Type().Elem())
		fields := slices.DeleteFunc(slices.Clone(plan.fields), func(f encField) bool { return f.hidden })
		if n := st.scalars(fields, new(reflect.Value), v.UnsafePointer(), map[string][]string{}); n != tt.fields || len(fields) != n || plan.scratch != tt.room || st.left < 0 {
			t.Errorf("%T: %d of %d fields need no reflection, want %d; there is room for %d values, want it for %d, and %d places are left", tt.src, n, len(fields), tt.fields, plan.scratch, tt.room, st.left)
		}
	}
}

// The code of a caller's that Encode runs besides encoders: to ask whether a struct is empty,
// or one that it holds, and for the text of an error.
type (
	hook       struct{ run func() bool }
	hookInside struct{ H hook }
	hookFunc   func() bool
)

func (h hook) IsZero() bool { return h.run() }

func (f hookFunc) String() string { return strconv.FormatBool(f()) }

// around has fields before and after one of the type T.
type around[T any] struct {
	A, B int
	L    []int
	P    []*int
	X    T `schema:",omitempty"`
	C    int
	S    string
}

// Code of the caller's finds all that comes before it complete in the map. What it writes there
// stays. If it panics, that is the error, and what comes before stays as well.
func TestEncodeRunsCodeOfTheCaller(t *testing.T) {
	t.Parallel()

	const a, b = 123456, 98765
	number, dst, seen := b, map[string][]string{}, map[string][]string{}
	var empty, panics bool
	run := func() bool {
		clear(seen)
		for key, values := range dst {
			if !strings.HasPrefix(key, "other") {
				seen[key] = slices.Clone(values)
			}
		}
		if panics {
			panic(errors.ErrUnsupported)
		}
		dst["C"], dst["S"], dst["own"] = []string{"own"}, []string{"own"}, []string{"own"}
		return empty
	}
	e := NewEncoder()
	e.RegisterEncoder(encodedNumber(0), func(reflect.Value) string { run(); return "x" })
	e.RegisterEncoder(hook{}, func(reflect.Value) string { return "x" })
	e.RegisterEncoder(hookInside{}, func(reflect.Value) string { return "x" })
	type always struct { // as around, but nothing is omitted
		A, B int
		L    []int
		P    []*int
		X    encodedNumber
		C    int
		S    string
	}
	list, pointers := []int{a, b}, []*int{&number, nil}
	for _, src := range []any{
		&around[encodedNumber]{a, b, list, pointers, 1, 7, "s"}, around[encodedNumber]{a, b, list, pointers, 1, 7, "s"}, &always{a, b, list, pointers, 1, 7, "s"},
		&around[[]encodedNumber]{a, b, list, pointers, []encodedNumber{1}, 7, "s"}, struct{ In *around[encodedNumber] }{&around[encodedNumber]{a, b, list, pointers, 1, 7, "s"}},
		&around[hook]{a, b, list, pointers, hook{run}, 7, "s"}, around[hook]{a, b, list, pointers, hook{run}, 7, "s"},
		&around[hookInside]{a, b, list, pointers, hookInside{hook{run}}, 7, "s"}, struct{ In *around[hook] }{&around[hook]{a, b, list, pointers, hook{run}, 7, "s"}},
		&around[hookFunc]{a, b, list, pointers, run, 7, "s"},
	} {
		for i := range 12 {
			others := []int{0, 1, 20}[i%3]
			empty, panics = i%6 > 2, i > 5
			_, named := src.(*around[hookFunc])
			if clear(dst); named && panics {
				continue // fmt sees to that
			}
			for n := range others {
				dst["other"+strconv.Itoa(n)] = nil
			}
			err := e.Encode(src, dst)
			for n := range others {
				delete(dst, "other"+strconv.Itoa(n))
			}
			want := map[string][]string{"A": {"123456"}, "B": {"98765"}, "L": {"123456", "98765"}, "P": {"98765", "null"}}
			if !reflect.DeepEqual(seen, want) {
				t.Errorf("%T with %d other keys: the code sees %q, want %q", src, others, seen, want)
			}
			if !panics {
				want["C"], want["S"], want["own"] = []string{"own", "7"}, []string{"own", "s"}, []string{"own"}
				if asked := strings.Contains(fmt.Sprintf("%T", src), "hook"); !named && (!asked || !empty) {
					want["X"] = []string{"x"}
				}
			}
			if !reflect.DeepEqual(dst, want) || errors.Is(err, errors.ErrUnsupported) != panics || (err != nil) != (panics || named) {
				t.Errorf("%T with %d other keys, empty %v, panics %v: got %q and error %v, want %q", src, others, empty, panics, dst, err, want)
			}
		}
	}

	// An encoder can change the list that its value is in. The next values are then those of
	// the new list, and there is an error if that has too few.
	two := []encodedStruct{{8}, {9}}
	type lists struct {
		P []*encodedStruct
		V []encodedStruct
	}
	for _, tt := range []struct {
		change func(src *lists)
		want   map[string][]string
	}{
		{func(src *lists) { src.P = src.P[:1] }, nil},
		{func(src *lists) { src.P = append(src.P, &two[0]) }, map[string][]string{"P": {"1", "2", "null"}, "V": {"3", "4"}}},
		{func(src *lists) { src.P = []*encodedStruct{nil, nil, &two[0]} }, map[string][]string{"P": {"1", "null", "8"}, "V": {"3", "4"}}},
		{func(src *lists) { src.V = two }, map[string][]string{"P": {"1", "2", "null"}, "V": {"8", "9"}}},
	} {
		src, got := &lists{[]*encodedStruct{{1}, {2}, nil}, []encodedStruct{{3}, {4}}}, map[string][]string{}
		e.RegisterEncoder(encodedStruct{}, func(v reflect.Value) string {
			if v.Field(0).Int() == 1 {
				defer tt.change(src)
			}
			return strconv.FormatInt(v.Field(0).Int(), 10)
		})
		if err := e.Encode(src, got); (err != nil) != (tt.want == nil) || err == nil && !reflect.DeepEqual(got, tt.want) {
			t.Errorf("got %q and error %v, want %q", got, err, tt.want)
		}
	}
}

// What nothing encodes is an error under the name of its type, and that under the names of the
// structs that lead there. It keeps no other field from being encoded.
func TestEncodeErrors(t *testing.T) {
	t.Parallel()

	type bad struct {
		A int
		C complex64
		E any
		L []encodedStruct
		P []*encodedStruct
		Q *[]int
		R [2]int
		m map[string]int
		N encodedNumber // has nil for an encoder
		S selfPointer
		B int
	}
	type held struct{ In *bad }
	src := &bad{A: 1, C: 3, P: []*encodedStruct{nil, {}}, Q: &[]int{4}, m: map[string]int{"x": 5}, S: new(selfPointer), B: 2}
	errs := MultiError{"complex64": errNoEncoder("(3+0i)"), "schema.encodedNumber": errNoEncoder("0")}
	for _, typ := range []string{"interface {}", "[]schema.encodedStruct", "[]*schema.encodedStruct", "*[]int", "[2]int", "map[string]int", "schema.selfPointer"} {
		errs[typ] = errNoEncoder(typ)
	}
	e := NewEncoder()
	e.RegisterEncoder(encodedNumber(0), nil)
	for _, tt := range []struct {
		src any
		err error
	}{
		{src, errs}, {*src, errs}, {struct{ In bad }{*src}, MultiError{"schema.bad": errs}}, {&struct{ In *held }{&held{src}}, MultiError{"schema.held": MultiError{"schema.bad": errs}}},
	} {
		dst := map[string][]string{}
		if err := e.Encode(tt.src, dst); !reflect.DeepEqual(err, tt.err) || !reflect.DeepEqual(dst, map[string][]string{"A": {"1"}, "B": {"2"}}) {
			t.Errorf("%T: got %q and error\n%#v, want\n%#v", tt.src, dst, err, tt.err)
		}
	}
	// An encoder does not get what is hidden.
	e.RegisterEncoder(bad{}, func(reflect.Value) string { return "custom" })
	if err := e.Encode(&held{src}, map[string][]string{}); err != nil {
		t.Errorf("with an encoder: got error %v", err)
	}
	for _, src := range []any{struct{ in *held }{&held{src}}, struct{ in held }{held{src}}} {
		if err := e.Encode(src, map[string][]string{}); !reflect.DeepEqual(err, error(MultiError{"schema.held": MultiError{"schema.bad": errs}})) {
			t.Errorf("%T: got error %v", src, err)
		}
	}
	if err := e.Encode(struct{ L []struct{} }{make([]struct{}, math.MaxInt/2)}, map[string][]string{}); err == nil {
		t.Error("a list of structs has no error")
	}
	type ring struct {
		L    []int
		Next *ring
	}
	round, dst := &ring{L: []int{1234}}, map[string][]string{}
	round.Next = round
	if err := e.Encode(round, dst); !errors.As(err, new(*cycleError)) || !reflect.DeepEqual(dst, map[string][]string{"L": {"1234"}}) {
		t.Errorf("a cycle: got %q and error %v", dst, err)
	}
	ptr := &struct{ A int }{}
	for _, src := range []any{nil, 5, "text", []int{1}, map[string]int{}, &[]int{1}, &ptr, (*encodedStruct)(nil)} {
		if err := e.Encode(src, map[string][]string{}); !errors.Is(err, errNotStruct) {
			t.Errorf("%T: got error %v, want %v", src, err, errNotStruct)
		}
	}
}

// The values of a struct share an array, and the texts of numbers an allocation, if the map has
// none of its keys. A text of more letters has its own, so that keeping one keeps little else.
func TestEncodeAllocations(t *testing.T) { //nolint:paralleltest // leastAllocated counts the allocations of every running test
	type (
		inner  struct{ C int }
		four   struct{ A, B, C, D int }
		stamps struct {
			A int
			T time.Time
			B int
			S string
			C *int
		}
		absent struct {
			A int
			P *[]int
			L []*map[int]int
		}
	)
	number, long := 1234, int64(math.MinInt64)
	at := &number
	e := NewEncoder()
	e.RegisterEncoder(time.Time{}, func(reflect.Value) string { return "day" })
	for _, tt := range []struct {
		src    any
		before string
		allocs uint64 // arrays and texts
		alone  string // the numbers whose texts no other can share an allocation with
	}{
		{&inner{1234}, "", 1 + 1, "C"},
		{&four{1234, 1234, 1234, 1234}, "", 1 + 1, ""},
		{&four{1, 2, 3, 4}, "", 1 + 0, ""}, // texts of small numbers are there already
		{&four{1, 2, 3, 4}, "x y z", 1 + 0, ""},
		{&four{1, 2, 3, 4}, "x y z v w", 4 + 0, ""}, // more keys than the struct has are not looked at
		{&four{1, 2, 3, 4}, "x A", 4 + 0, ""},
		{&struct {
			In inner
			B  int
		}{inner{1234}, 1234}, "", 1 + 1, ""},
		{&struct {
			A  int
			In *inner
			B  int
		}{1234, &inner{1234}, 1234}, "", 2 + 2, ""},
		{&struct {
			A int
			L []int
		}{1234, []int{1234}}, "", 2 + 1, ""},
		{&struct {
			A int
			P []*int
		}{1234, []*int{&number}}, "", 2 + 1, ""},
		{&stamps{1234, time.Time{}, 1234, "", &number}, "", 3 + 2, "A"},
		{&absent{A: 1234, L: []*map[int]int{}}, "", 1 + 1, "A"},
		{&struct {
			A int
			T time.Time `schema:",omitempty"` // is asked whether it is zero where it is
			N int       `schema:",omitempty"` // leaves its place in the array to no encoder
			B int
		}{A: 1234, T: time.Unix(1, 0), B: 1234}, "", 2 + 2, "A"},
		{&struct {
			A **int
			T time.Time
			B **int
		}{&at, time.Time{}, &at}, "", 2 + 2, ""}, // what an encoder returns shares no array
		{&struct {
			A bool
			B *int64
			C uint32
		}{true, &long, 1 << 31}, "", 1 + 1, ""},
	} {
		dst, alone := make(map[string][]string, 16), ""
		if allocs, _ := leastAllocated(func() {
			clear(dst)
			for key := range strings.FieldsSeq(tt.before) {
				dst[key] = nil
			}
			if err := e.Encode(tt.src, dst); err != nil {
				t.Error(err)
			}
		}); allocs != tt.allocs {
			t.Errorf("%T with %q before: %d allocations, want %d", tt.src, tt.before, allocs, tt.allocs)
		}
		typ := reflect.TypeOf(tt.src).Elem()
		for i, f := range e.structInfo(typ).fields {
			if f.alone {
				alone += f.name
			}
			if i == 0 && sharedEncTypes.get("schema", typ).fields[0].alone {
				t.Errorf("%T: the plan has written to what all plans share", tt.src)
			}
		}
		if alone != tt.alone {
			t.Errorf("%T: %q are alone, want %q", tt.src, alone, tt.alone)
		}
	}
	dst := map[string][]string{}
	if err := e.Encode(&struct {
		A uint32
		B float64
		C *int64
	}{1 << 31, 1e300, &long}, dst); err != nil || unsafe.Pointer(&dst["A"][0]) != unsafe.Add(unsafe.Pointer(&dst["C"][0]), unsafe.Sizeof("")) || len(dst["B"][0]) <= maxScratchValueLen {
		t.Errorf("the values around a long one do not share an array, or it is short: %q, error %v", dst, err)
	}
	// Encode does not keep the map, so that a caller can have a small one on its stack.
	src := &inner{1}
	if allocs, _ := leastAllocated(func() {
		dst := make(map[string][]string, 4)
		if err := e.Encode(src, dst); err != nil || dst["C"][0] != "1" {
			t.Errorf("got error %v and %d keys", err, len(dst))
		}
	}); allocs != 1 {
		t.Errorf("with a map on the stack: %d allocations, want 1 for the value", allocs)
	}
}

// Encoders without registered encoders share what they find out about a type. One with such, or
// with another tag, has its own. If it is reconfigured during a call, the structs behind pointers
// that follow go by the new configuration. They can write a key again, or have numbers where
// there were none.
func TestEncodersOfOtherConfigurations(t *testing.T) {
	t.Parallel()

	type inner struct {
		A int           `form:"a" schema:"b"`
		N encodedNumber `form:"n" schema:"n"`
	}
	type S struct {
		A    int           `form:"a" schema:"a"`
		N    encodedNumber `form:"n" schema:"m"`
		Then time.Time     `form:"then" schema:"then"`
		In   *inner        `form:"in" schema:"in"`
	}
	number := func(text string) func(e *Encoder) {
		return func(e *Encoder) { e.RegisterEncoder(encodedNumber(0), func(reflect.Value) string { return text }) }
	}
	stamp := func(during func(e *Encoder)) func(e *Encoder) {
		return func(e *Encoder) {
			e.RegisterEncoder(time.Time{}, func(reflect.Value) string { during(e); return "now" })
		}
	}
	form := func(e *Encoder) { e.SetAliasTag("form") }
	plain := func(e *Encoder) {}
	for range 2 {
		for name, tt := range map[string]struct {
			configure func(e *Encoder)
			want      map[string][]string
		}{
			"plain":              {stamp(plain), map[string][]string{"a": {"1"}, "m": {"2"}, "then": {"now"}, "b": {"3"}, "n": {"4"}}},
			"another tag":        {func(e *Encoder) { stamp(plain)(e); form(e) }, map[string][]string{"a": {"1", "3"}, "n": {"2", "4"}, "then": {"now"}}},
			"an encoder":         {func(e *Encoder) { stamp(plain)(e); number("x")(e) }, map[string][]string{"a": {"1"}, "m": {"x"}, "then": {"now"}, "b": {"3"}, "n": {"x"}}},
			"another tag during": {stamp(form), map[string][]string{"a": {"1", "3"}, "m": {"2"}, "then": {"now"}, "n": {"4"}}},
			"an encoder during":  {stamp(number("x")), map[string][]string{"a": {"1"}, "m": {"2"}, "then": {"now"}, "b": {"3"}, "n": {"x"}}},
			"none during":        {func(e *Encoder) { number("x")(e); stamp(func(e *Encoder) { number("y")(e); form(e) })(e) }, map[string][]string{"a": {"1", "3"}, "m": {"x"}, "then": {"now"}, "n": {"y"}}},
		} {
			e, dst := NewEncoder(), map[string][]string{}
			tt.configure(e)
			if err := e.Encode(&S{A: 1, N: 2, In: &inner{3, 4}}, dst); err != nil || !reflect.DeepEqual(dst, tt.want) {
				t.Errorf("%s: got %q and error %v, want %q", name, dst, err, tt.want)
			}
		}
	}
}

// A program that makes types or tags at run time does not fill the memory with what is known of
// them. The store of all encoders keeps the first few, under a tag of its own.
func TestEncTypesKeepTheFirst(t *testing.T) {
	t.Parallel()

	const bound = 4
	types, tag, store := slotTypes(3*bound), []byte("tag"), &encTypes{max: bound}
	first := map[reflect.Type]*encType{}
	for i, typ := range types {
		first[typ] = store.get(utils.UnsafeString(tag), typ)
		if again := store.get("tag", typ); (again == first[typ]) != (i < bound) {
			t.Errorf("type %d is kept: %v", i, again == first[typ])
		}
	}
	copy(tag, "???")
	for i, typ := range types {
		if again := store.get("tag", typ); (again == first[typ]) != (i < bound) {
			t.Errorf("type %d is kept after the caller's tag changed: %v", i, again == first[typ])
		}
		if store.get("other", typ) == nil {
			t.Errorf("type %d is unknown by another tag", i)
		}
	}
	if len(store.types) != bound {
		t.Errorf("the store holds %d types", len(store.types))
	}
	// What two calls find out at the same time is kept once.
	var other *encType
	typ := &seenMeanwhile{Type: types[0]}
	store = &encTypes{max: 1}
	typ.meanwhile = func() { other = store.get("tag", typ) }
	if got := store.get("tag", typ); got != other || len(store.types) != 1 {
		t.Errorf("a call kept what it found out after another one had: %v, want %v", got, other)
	}
}

// seenMeanwhile is a struct type that another call finds out about while the first one is at it.
type seenMeanwhile struct {
	reflect.Type
	meanwhile func()
}

func (t *seenMeanwhile) NumField() int {
	if run := t.meanwhile; run != nil {
		t.meanwhile = nil
		run()
	}
	return t.Type.NumField()
}

// After the first call with a type of source, its plan is found by the address of that type alone,
// until the encoder is reconfigured. A nil pointer is refused all the same. Goroutines can share
// the encoder from the first call on.
func TestSourcesFoundByTheirType(t *testing.T) {
	t.Parallel()

	types, e := slotTypes(64), NewEncoder()
	for _, tag := range []string{"schema", "form"} {
		e.SetAliasTag(tag)
		var wg sync.WaitGroup
		for g := range 8 {
			wg.Go(func() {
				for i := range 2 * len(types) {
					i = (i + 8*g) % len(types)
					name, src, dst := types[i].Field(0).Name, reflect.New(types[i]), map[string][]string{}
					src.Elem().Field(0).SetString(name)
					if err := errors.Join(e.Encode(src.Interface(), dst), e.Encode(src.Elem().Interface(), dst)); err != nil || !reflect.DeepEqual(dst, map[string][]string{name: {name, name}}) {
						t.Errorf("%s: got %q and error %v", name, dst, err)
					}
				}
			})
		}
		wg.Wait()
		for _, typ := range types {
			for _, src := range []reflect.Type{typ, reflect.PointerTo(typ)} {
				// Calls at the same time can each make a plan, of which any will do.
				if got := e.encRoots.find(typeAddr(src)); got == nil || got.plan.typ != typ || got.plan.gen != e.config.gen || got.pointer != (src != typ) {
					t.Errorf("tag %q: the source's type %v leads to %v", tag, src, got)
				}
			}
			if err := e.Encode(reflect.Zero(reflect.PointerTo(typ)).Interface(), map[string][]string{}); !errors.Is(err, errNotStruct) {
				t.Errorf("a nil pointer: got error %v", err)
			}
		}
	}
	if e.SetAliasTag("schema"); e.encRoots.find(typeAddr(types[0])) != nil {
		t.Error("found by a new configuration before the first call")
	}
}

// What a call finds out about its struct is not left for later calls if the encoder was
// reconfigured meanwhile, and a plan is of the generation that it is made from.
func TestEncoderReconfiguredMeanwhile(t *testing.T) {
	t.Parallel()

	type S struct {
		A int `a:"even" b:"odd"`
	}
	typ, e := reflect.TypeFor[S](), NewEncoder()
	e.structInfo(typ)
	whileItWaits(t, &e.l, func() { e.root(typ) }, func() {
		e.config.gen++
		e.encGen.Store(e.config.gen)
	})
	if e.encRoots.find(typeAddr(typ)) != nil {
		t.Error("a later call finds what the one before found out")
	}

	// This call is about to read the configuration when that changes.
	e, plans := NewEncoder(), make(chan *encPlan)
	e.reconfigure(func(c *encConfig) {
		go func() { plans <- e.structInfo(typ) }()
		time.Sleep(5 * time.Millisecond)
		c.tag = "b"
	})
	if p := <-plans; p.gen != 1 || p.fields[0].name != "odd" {
		t.Errorf("the plan of the name %q is of generation %d", p.fields[0].name, p.gen)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 300 {
			e.SetAliasTag("a")
			e.SetAliasTag("b")
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if p := e.structInfo(typ); p.fields[0].name != []string{"even", "odd"}[p.gen%2] {
			t.Fatalf("the plan of generation %d has the name %q", p.gen, p.fields[0].name)
		}
	}
	if p := e.structInfo(typ); p.gen != 601 {
		t.Errorf("after 601 changes the plan is of generation %d", p.gen)
	}
}

// BenchmarkNewEncoder sets up an encoder and encodes one struct with it. Another encoder has seen
// the struct before.
func BenchmarkNewEncoder(b *testing.B) {
	src := &struct {
		ID   string `schema:"id"`
		Page int    `schema:"page,omitempty"`
		Line benchLine
		Next *benchLine
	}{ID: "o1", Page: 2, Next: new(benchLine)}
	b.ReportAllocs()
	for b.Loop() {
		if err := NewEncoder().Encode(src, map[string][]string{}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkManyTypesEncode encodes a number of types in turn.
func BenchmarkManyTypesEncode(b *testing.B) {
	for _, n := range []int{1, 8, 32, 128} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			e, types, dst := NewEncoder(), slotTypes(n), map[string][]string{}
			sources := make([]any, n)
			for i, typ := range types {
				sources[i] = reflect.New(typ).Interface()
			}
			for i := 0; b.Loop(); i = (i + 7) % n {
				clear(dst)
				if err := e.Encode(sources[i], dst); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

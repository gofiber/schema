package schema

import (
	"fmt"
	"net/mail"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// See https://github.com/gofiber/schema/issues/117.
func TestDefaultsOfPromotedFieldsAppliedOnlyWhenMissing(t *testing.T) {
	t.Parallel()

	type Paging struct {
		Page int `schema:"page,default:1"`
	}
	type ByValue struct {
		Paging
		Limit int `schema:"limit,default:50"`
	}
	type ByPointer struct {
		*Paging
		Limit int `schema:"limit,default:50"`
	}

	for _, key := range []string{"page", "Paging.page"} {
		src := map[string][]string{key: {"0"}, "limit": {"0"}}

		var v ByValue
		if err := NewDecoder().Decode(&v, src); err != nil {
			t.Fatal(err)
		}
		if v.Page != 0 || v.Limit != 0 {
			t.Errorf("%s=0 by value: got page=%d limit=%d, want 0 and 0", key, v.Page, v.Limit)
		}

		var p ByPointer
		if err := NewDecoder().Decode(&p, src); err != nil {
			t.Fatal(err)
		}
		if p.Paging == nil || p.Page != 0 || p.Limit != 0 {
			t.Errorf("%s=0 by pointer: got %+v limit=%d, want 0 and 0", key, p.Paging, p.Limit)
		}
	}

	var v ByValue
	if err := NewDecoder().Decode(&v, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if v.Page != 1 || v.Limit != 50 {
		t.Errorf("missing: got page=%d limit=%d, want 1 and 50", v.Page, v.Limit)
	}
}

func TestDefaultsOfShadowedFieldsKeepDottedPath(t *testing.T) {
	t.Parallel()

	type Emb struct {
		P int `schema:"p,default:7"`
	}
	type Out struct {
		Emb
		P int `schema:"p,default:9"`
	}

	var a Out
	if err := NewDecoder().Decode(&a, map[string][]string{"p": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if a.P != 0 || a.Emb.P != 7 {
		t.Errorf("p=0: got outer=%d emb=%d, want 0 and 7", a.P, a.Emb.P)
	}

	var b Out
	if err := NewDecoder().Decode(&b, map[string][]string{"Emb.p": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if b.P != 9 || b.Emb.P != 0 {
		t.Errorf("Emb.p=0: got outer=%d emb=%d, want 9 and 0", b.P, b.Emb.P)
	}
}

func TestDefaultsOfStructNestedInEmbeddedRespectPromotedKey(t *testing.T) {
	t.Parallel()

	type Inner struct {
		X int `schema:"x,default:3"`
	}
	type Paging struct {
		Inner Inner `schema:"inner"`
	}
	type Outer struct {
		Paging
	}

	for _, key := range []string{"inner.x", "Paging.inner.x"} {
		var v Outer
		if err := NewDecoder().Decode(&v, map[string][]string{key: {"0"}}); err != nil {
			t.Fatal(err)
		}
		if v.Inner.X != 0 {
			t.Errorf("%s=0: got %d, want 0", key, v.Inner.X)
		}
	}

	var v Outer
	if err := NewDecoder().Decode(&v, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if v.Inner.X != 3 {
		t.Errorf("missing: got %d, want 3", v.Inner.X)
	}
}

func TestDefaultsOfDoubleEmbeddedFieldAppliedOnlyWhenMissing(t *testing.T) {
	t.Parallel()

	type B struct {
		X int `schema:"x,default:5"`
	}
	type A struct{ B }
	type Outer struct{ A }

	for _, key := range []string{"x", "A.B.x"} {
		var v Outer
		if err := NewDecoder().Decode(&v, map[string][]string{key: {"0"}}); err != nil {
			t.Fatal(err)
		}
		if v.X != 0 {
			t.Errorf("%s=0: got %d, want 0", key, v.X)
		}
	}
}

func TestDefaultsOfFieldShadowedTwoLevelsDown(t *testing.T) {
	t.Parallel()

	type In struct {
		X int `schema:"x,default:3"`
	}
	type B struct {
		Inner In `schema:"inner"`
	}
	type A struct{ B }
	type Outer struct {
		A
		Inner In `schema:"inner"`
	}

	var v Outer
	if err := NewDecoder().Decode(&v, map[string][]string{"inner.x": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if v.Inner.X != 0 || v.B.Inner.X != 3 {
		t.Errorf("inner.x=0: got outer=%d deep=%d, want 0 and 3", v.Inner.X, v.B.Inner.X)
	}
}

func TestDefaultsOfShadowedNamedStructIgnoreBareKey(t *testing.T) {
	t.Parallel()

	type In struct {
		X int `schema:"x,default:3"`
	}
	type Emb struct {
		Inner In `schema:"inner"`
	}
	type Out struct {
		Emb
		Inner In `schema:"inner"`
	}

	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	var v Out
	if err := d.Decode(&v, map[string][]string{"x": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if v.Inner.X != 3 || v.Emb.Inner.X != 3 {
		t.Errorf("x=0: got outer=%d emb=%d, want 3 and 3", v.Inner.X, v.Emb.Inner.X)
	}
}

func TestDefaultsOfDeepEmbeddedFieldsNotPromotedByMiddle(t *testing.T) {
	t.Parallel()

	type B struct {
		X int `schema:"x,default:5"`
	}
	type C struct {
		X int `schema:"x,default:6"`
	}
	type ShadowedInA struct {
		B
		X int `schema:"x,default:7"`
	}
	type AmbiguousInA struct {
		B
		C
	}

	var s struct{ ShadowedInA }
	if err := NewDecoder().Decode(&s, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if s.X != 7 || s.B.X != 5 {
		t.Errorf("shadowed: got a=%d b=%d, want 7 and 5", s.X, s.B.X)
	}

	var sx struct{ ShadowedInA }
	if err := NewDecoder().Decode(&sx, map[string][]string{"x": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if sx.X != 0 || sx.B.X != 5 {
		t.Errorf("shadowed x=0: got a=%d b=%d, want 0 and 5", sx.X, sx.B.X)
	}

	var sb struct{ ShadowedInA }
	if err := NewDecoder().Decode(&sb, map[string][]string{"ShadowedInA.B.x": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if sb.X != 7 || sb.B.X != 0 {
		t.Errorf("shadowed ShadowedInA.B.x=0: got a=%d b=%d, want 7 and 0", sb.X, sb.B.X)
	}

	var a struct{ AmbiguousInA }
	if err := NewDecoder().Decode(&a, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if a.B.X != 5 || a.C.X != 6 {
		t.Errorf("ambiguous: got b=%d c=%d, want 5 and 6", a.B.X, a.C.X)
	}
}

func TestDefaultsOfDeepEmbeddedPointerAllocated(t *testing.T) {
	t.Parallel()

	type D struct {
		Z int `schema:"z,default:1"`
	}
	type B struct{ *D }
	type A struct{ B }
	type Outer struct{ A }

	var v Outer
	if err := NewDecoder().Decode(&v, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if v.D == nil || v.Z != 1 {
		t.Errorf("got %+v, want allocated D with z=1", v.D)
	}
}

type defaultLeaf struct {
	index []int
	segs  []string
}

// collectDefaultLeaves lists the int fields with a default reachable through
// struct values and embedded pointers, with their declared segment chain.
func collectDefaultLeaves(t reflect.Type, index []int, segs []string, out *[]defaultLeaf) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("schema"), ",")
		if name == "-" || !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		idx := append(append([]int{}, index...), i)
		sg := append(append([]string{}, segs...), name)
		ft := f.Type
		if f.Anonymous && ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch {
		case ft.Kind() == reflect.Struct:
			collectDefaultLeaves(ft, idx, sg, out)
		case ft.Kind() == reflect.Int && strings.Contains(opts, "default:"):
			*out = append(*out, defaultLeaf{idx, sg})
		}
	}
}

func leafInts(v reflect.Value, leaves []defaultLeaf) []int64 {
	out := make([]int64, len(leaves))
	for i, l := range leaves {
		f, err := v.FieldByIndexErr(l.index)
		if err != nil {
			out[i] = -1
			continue
		}
		out[i] = f.Int()
	}
	return out
}

// Every key the decoder resolves to a defaulted field must keep a provided
// zero there, whichever embedded segments it spells out or skips.
func TestDefaultsKeepProvidedZeroForEveryResolvingKey(t *testing.T) {
	t.Parallel()

	type Paging struct {
		Page int `schema:"page,default:1"`
	}
	type In struct {
		X int `schema:"x,default:3"`
	}
	type B struct {
		X int `schema:"x,default:5"`
	}
	type C struct {
		X int `schema:"x,default:6"`
	}
	type BIn struct {
		Inner In `schema:"inner"`
	}
	type D struct {
		Z int `schema:"z,default:1"`
	}
	type BD struct{ *D }
	type Emb struct {
		P int `schema:"p,default:7"`
	}
	type ShadowedInA struct {
		B
		X int `schema:"x,default:7"`
	}
	type AmbiguousInA struct {
		B
		C
	}
	type AB struct{ B }
	type ABIn struct{ BIn }
	type ABD struct{ BD }

	shapes := []any{
		struct {
			Paging
			Limit int `schema:"limit,default:50"`
		}{},
		struct{ *Paging }{},
		struct {
			Emb
			P int `schema:"p,default:9"`
		}{},
		struct{ BIn }{},
		struct{ AB }{},
		struct{ ABIn }{},
		struct {
			ABIn
			Inner In `schema:"inner"`
		}{},
		struct {
			BIn
			Inner In `schema:"inner"`
		}{},
		struct{ ShadowedInA }{},
		struct{ AmbiguousInA }{},
		struct{ ABD }{},
	}

	for _, shape := range shapes {
		typ := reflect.TypeOf(shape)
		var leaves []defaultLeaf
		collectDefaultLeaves(typ, nil, nil, &leaves)

		decode := func(src map[string][]string) []int64 {
			d := NewDecoder()
			d.IgnoreUnknownKeys(true)
			v := reflect.New(typ)
			if err := d.Decode(v.Interface(), src); err != nil {
				t.Fatalf("%v %v: %v", typ, src, err)
			}
			return leafInts(v.Elem(), leaves)
		}
		defaults := decode(map[string][]string{})

		for _, l := range leaves {
			last := len(l.segs) - 1
			for mask := 0; mask < 1<<last; mask++ {
				var segs []string
				for i := range last {
					if mask&(1<<i) != 0 {
						segs = append(segs, l.segs[i])
					}
				}
				key := strings.Join(append(segs, l.segs[last]), ".")

				landed := -1
				for i, got := range decode(map[string][]string{key: {"42"}}) {
					if got == 42 {
						landed = i
					}
				}
				if landed < 0 {
					continue
				}
				got := decode(map[string][]string{key: {"0"}})
				for i := range leaves {
					want := defaults[i]
					if i == landed {
						want = 0
					}
					if got[i] != want {
						t.Errorf("%v %s=0: field %v got %d, want %d", typ, key, leaves[i].segs, got[i], want)
					}
				}
			}
		}
	}
}

func TestDefaultsBehindPromotedPointerRespectEveryKey(t *testing.T) {
	t.Parallel()

	type Node struct {
		V int `schema:"v,default:1"`
	}
	type Emb struct {
		Next *Node `schema:"next"`
	}
	type Out struct{ Emb }

	for _, key := range []string{"next.v", "Emb.next.v"} {
		var v Out
		if err := NewDecoder().Decode(&v, map[string][]string{key: {"0"}}); err != nil {
			t.Fatal(err)
		}
		if v.Next == nil || v.Next.V != 0 {
			t.Errorf("%s=0: got %+v, want v=0", key, v.Next)
		}
	}
}

type DefaultTaggedPaging struct {
	Page int `schema:"page,default:1"`
}

// A default tag on the embedded field itself must not hide its fields' spellings.
func TestDefaultsInsideDefaultTaggedEmbeddedStruct(t *testing.T) {
	t.Parallel()

	type R struct {
		*DefaultTaggedPaging `schema:"pg,default:x"`
	}

	for _, key := range []string{"page", "pg.page"} {
		var v R
		if err := NewDecoder().Decode(&v, map[string][]string{key: {"0"}}); err != nil {
			t.Fatal(err)
		}
		if v.DefaultTaggedPaging == nil || v.Page != 0 {
			t.Errorf("%s=0: got %+v, want page=0", key, v.DefaultTaggedPaging)
		}
	}
}

type (
	DeepL0 struct {
		X int `schema:"x,default:5"`
	}
	DeepL1  struct{ DeepL0 }
	DeepL2  struct{ DeepL1 }
	DeepL3  struct{ DeepL2 }
	DeepL4  struct{ DeepL3 }
	DeepL5  struct{ DeepL4 }
	DeepL6  struct{ DeepL5 }
	DeepL7  struct{ DeepL6 }
	DeepL8  struct{ DeepL7 }
	DeepL9  struct{ DeepL8 }
	DeepL10 struct{ DeepL9 }
)

// Spellings double per embedding level, and each of them keeps a provided zero.
func TestDefaultsThroughDeepEmbeddingChain(t *testing.T) {
	t.Parallel()

	levels := []string{"DeepL9", "DeepL8", "DeepL7", "DeepL6", "DeepL5", "DeepL4", "DeepL3", "DeepL2", "DeepL1", "DeepL0"}
	d := NewDecoder()
	for mask := range 1 << len(levels) {
		var segs []string
		for i, level := range levels {
			if mask&(1<<i) != 0 {
				segs = append(segs, level)
			}
		}
		key := strings.Join(append(segs, "x"), ".")
		for _, sent := range []int{42, 0} {
			var v DeepL10
			if err := d.Decode(&v, map[string][]string{key: {strconv.Itoa(sent)}}); err != nil {
				t.Fatal(err)
			}
			if v.X != sent {
				t.Errorf("%s=%d: got %d", key, sent, v.X)
			}
		}
	}
}

type (
	UnsupportedDefaultInner struct {
		Y int `schema:"y"`
	}
	UnsupportedDefaultEmb struct{ *UnsupportedDefaultInner }
)

func TestDefaultTaggedEmbeddedStructStillReportsUnsupported(t *testing.T) {
	t.Parallel()

	type R struct {
		UnsupportedDefaultEmb `schema:"e,default:x"`
	}

	var v R
	err := NewDecoder().Decode(&v, map[string][]string{})
	if err == nil || !strings.Contains(err.Error(), errUnsupportedDefault.Error()) {
		t.Errorf("got err=%v, want %v", err, errUnsupportedDefault)
	}
	if v.UnsupportedDefaultInner != nil {
		t.Error("embedded pointer under a defaulted struct was allocated")
	}
}

func TestDefaultsBehindPromotedPointerWithReembedding(t *testing.T) {
	t.Parallel()

	type Emb2 struct {
		V int `schema:"v,default:1"`
	}
	type N struct{ Emb2 }
	type Emb struct {
		Next *N `schema:"next"`
	}
	type Out struct{ Emb }

	for _, key := range []string{"next.v", "next.Emb2.v", "Emb.next.v", "Emb.next.Emb2.v"} {
		var v Out
		if err := NewDecoder().Decode(&v, map[string][]string{key: {"0"}}); err != nil {
			t.Fatal(err)
		}
		if v.Next == nil || v.Next.V != 0 {
			t.Errorf("%s=0: got %+v, want v=0", key, v.Next)
		}
	}
}

// A struct behind a named pointer is reached whichever of the embedded structs
// above the pointer the key names, and a zero sent under any of those
// spellings is kept, as the decoder is the one to say which field a key names.
func TestDefaultsBehindPointerRespectEverySpellingAbove(t *testing.T) {
	t.Parallel()

	type Sort struct {
		By    string `schema:"by"`
		Limit int    `schema:"limit,default:20"`
	}
	type Paging struct {
		Sort *Sort `schema:"sort"`
	}
	type Common struct{ Paging }
	type List struct {
		Common
		Query string `schema:"q"`
	}

	type P2 struct {
		X int `schema:"x,default:5"`
	}
	type E2 struct {
		P2 *P2 `schema:"p2"`
	}
	type P1 struct{ E2 }
	type E1 struct {
		P1 *P1 `schema:"p1"`
	}
	type Chain struct{ E1 }

	d := NewDecoder()
	decode := func(dst any, key, value string, pairs bool) {
		t.Helper()
		var err error
		if pairs {
			err = d.DecodeValues(dst, []string{key}, []string{value})
		} else {
			err = d.Decode(dst, map[string][]string{key: {value}})
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		keys []string
		got  func(key, value string, pairs bool) int
	}{
		{
			keys: []string{"sort.limit", "Paging.sort.limit", "Common.sort.limit", "Common.Paging.sort.limit"},
			got: func(key, value string, pairs bool) int {
				var l List
				decode(&l, key, value, pairs)
				return l.Sort.Limit
			},
		},
		{
			keys: []string{"p1.p2.x", "E1.p1.p2.x", "p1.E2.p2.x", "E1.p1.E2.p2.x"},
			got: func(key, value string, pairs bool) int {
				var c Chain
				decode(&c, key, value, pairs)
				return c.P1.P2.X
			},
		},
	}
	for _, tc := range tests {
		for _, key := range tc.keys {
			for _, sent := range []int{7, 0} {
				for _, pairs := range []bool{false, true} {
					if got := tc.got(key, strconv.Itoa(sent), pairs); got != sent {
						t.Errorf("%s=%d (pairs=%v): got %d", key, sent, pairs, got)
					}
				}
			}
		}
	}
}

// The decoder matches a key to a field in any case, so a zero sent in another
// case is kept as one sent in the declared case is, and so is an empty value
// that ZeroEmpty turns into a zero.
func TestDefaultsKeepProvidedZeroInAnotherCase(t *testing.T) {
	t.Parallel()

	type Paging struct {
		Limit int `schema:"limit,default:20"`
	}
	type S struct {
		Paging
		Public bool   `schema:"public,default:true"`
		Sort   string `schema:"sort,default:newest"`
	}
	d := NewDecoder()
	d.ZeroEmpty(true)
	for _, src := range []map[string][]string{
		{"limit": {"0"}, "public": {"false"}, "sort": {""}},
		{"Limit": {"0"}, "PUBLIC": {"false"}, "Sort": {""}},
		{"PAGING.LIMIT": {"0"}, "Public": {"false"}, "SORT": {""}},
	} {
		var s S
		if err := d.Decode(&s, src); err != nil {
			t.Fatal(err)
		}
		if s != (S{}) {
			t.Errorf("%v: got %+v, want every field zero", src, s)
		}
	}
	var s S
	if err := d.Decode(&s, map[string][]string{"LIMIT": {"0"}}); err != nil {
		t.Fatal(err)
	}
	if want := (S{Public: true, Sort: "newest"}); s != want {
		t.Errorf("LIMIT=0: got %+v, want %+v", s, want)
	}
}

type providedNode struct {
	V    int           `schema:"v,default:1"`
	On   bool          `schema:"on,default:true"`
	Next *providedNode `schema:"next"`
}

// More zeros than the record of them holds inline are kept as well, and the
// fields beside them that no key names still take their defaults.
func TestDefaultsKeepManyProvidedZeros(t *testing.T) {
	t.Parallel()

	const nodes = 61
	var keys, values []string
	prefix := ""
	for i := range nodes {
		if i%2 == 0 {
			keys, values = append(keys, prefix+"v", prefix+"V"), append(values, "0", "0")
		}
		if i%3 == 0 {
			keys, values = append(keys, prefix+"on"), append(values, "false")
		}
		prefix += "next."
	}
	src := make(map[string][]string, len(keys))
	for i, key := range keys {
		src[key] = values[i : i+1]
	}
	check := func(t *testing.T, n *providedNode) {
		t.Helper()
		for i := range nodes {
			if n == nil {
				t.Fatalf("node %d is nil", i)
			}
			if wantV, wantOn := i%2, i%3 != 0; n.V != wantV || n.On != wantOn {
				t.Errorf("node %d: got v=%d on=%v, want v=%d on=%v", i, n.V, n.On, wantV, wantOn)
			}
			n = n.Next
		}
	}
	d := NewDecoder()
	var fromMap, fromPairs providedNode
	if err := d.Decode(&fromMap, src); err != nil {
		t.Fatal(err)
	}
	check(t, &fromMap)
	if err := d.DecodeValues(&fromPairs, keys, values); err != nil {
		t.Fatal(err)
	}
	check(t, &fromPairs)
}

// Naming the fields that have a default costs a call no allocation, whether
// the keys send zeros or not, and neither does the walk that then looks at
// them.
func TestDefaultsOfProvidedFieldsDoNotAllocate(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type S struct {
		A int    `schema:"a,default:1"`
		B int    `schema:"b,default:2"`
		C int    `schema:"c,default:3"`
		D int    `schema:"d,default:4"`
		E bool   `schema:"e,default:true"`
		F bool   `schema:"f,default:true"`
		G bool   `schema:"g,default:true"`
		H bool   `schema:"h,default:true"`
		I string `schema:"i,default:x"`
		J string `schema:"j,default:y"`
	}
	keys := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	d := NewDecoder()
	for _, values := range [][]string{
		{"5", "6", "7", "8", "false", "false", "false", "false", "v", "w"},
		{"0", "0", "0", "0", "false", "false", "false", "false", "v", "w"},
	} {
		var s S
		if err := d.DecodeValues(&s, keys, values); err != nil {
			t.Fatal(err)
		}
		if s.A != 5 && s.A != 0 || s.E || s.H || s.J != "w" {
			t.Fatalf("%v: got %+v", values, s)
		}
		if allocs := testing.AllocsPerRun(100, func() {
			_ = d.DecodeValues(&s, keys, values) //nolint:errcheck // checked above
		}); allocs != 0 {
			t.Errorf("%v: DecodeValues allocated %v times per run", values, allocs)
		}
	}
}

// wholeMoney is decoded as a whole by a converter.
type wholeMoney struct {
	Amount int    `schema:"amount,default:7"`
	Cur    string `schema:"cur"`
}

// wholeEmail unmarshals itself and embeds a pointer, as the Email of the
// package documentation does.
type wholeEmail struct {
	*mail.Address
}

func (e *wholeEmail) UnmarshalText(text []byte) (err error) {
	e.Address, err = mail.ParseAddress(string(text))
	return err
}

// wholeStamp unmarshals itself only through the time.Time it embeds.
type wholeStamp struct {
	time.Time
	Zone string `schema:"zone,default:UTC"`
}

// A struct that a converter or encoding.TextUnmarshaler decodes as a whole
// takes the defaults of its fields as any other struct does. No key names
// such a field, so one left zero is defaulted whether the struct's own key
// was sent or not, and the nil embedded pointers in the struct are allocated,
// so that the fields promoted through them can be read.
func TestDefaultsInsideStructsDecodedWhole(t *testing.T) {
	t.Parallel()

	type S struct {
		Price   wholeMoney  `schema:"price"`
		PP      *wholeMoney `schema:"pp"`
		Primary wholeEmail  `schema:"primary"`
		At      wholeStamp  `schema:"at"`
	}
	newDecoder := func() *Decoder {
		d := NewDecoder()
		d.RegisterConverter(wholeMoney{}, func(s string) reflect.Value {
			var m wholeMoney
			if _, err := fmt.Sscanf(s, "%d %s", &m.Amount, &m.Cur); err != nil {
				return reflect.Value{}
			}
			return reflect.ValueOf(m)
		})
		return d
	}

	// Nothing sent: a nil pointer stays nil, and one the caller set is walked.
	var unset S
	if err := newDecoder().Decode(&unset, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if unset.Price.Amount != 7 || unset.PP != nil || unset.At.Zone != "UTC" || unset.Primary.Address == nil {
		t.Errorf("nothing sent: got %+v", unset)
	}
	set := S{PP: &wholeMoney{}}
	if err := newDecoder().Decode(&set, map[string][]string{}); err != nil {
		t.Fatal(err)
	}
	if set.PP.Amount != 7 {
		t.Errorf("nothing sent, pointer set: got amount %d, want 7", set.PP.Amount)
	}

	// Every key sent: what the converter or the unmarshaler left zero is defaulted.
	var sent S
	src := map[string][]string{
		"price":   {"0 USD"},
		"pp":      {"0 EUR"},
		"primary": {"a@b.c"},
		"at":      {"2026-01-02T03:04:05Z"},
	}
	if err := newDecoder().Decode(&sent, src); err != nil {
		t.Fatal(err)
	}
	if sent.Price != (wholeMoney{Amount: 7, Cur: "USD"}) || sent.PP == nil || *sent.PP != (wholeMoney{Amount: 7, Cur: "EUR"}) {
		t.Errorf("sent: got price %+v, pp %+v", sent.Price, sent.PP)
	}
	if addr := sent.Primary.Address; sent.At.Zone != "UTC" || sent.At.Year() != 2026 || addr == nil || addr.Address != "a@b.c" {
		t.Errorf("sent: got at %+v, primary %+v", sent.At, addr)
	}

	// A key below such a struct is unknown, and keeps no default from the field it spells.
	var below S
	d := newDecoder()
	d.IgnoreUnknownKeys(true)
	if err := d.Decode(&below, map[string][]string{"price.amount": {"0"}, "at.zone": {""}}); err != nil {
		t.Fatal(err)
	}
	if below.Price.Amount != 7 || below.At.Zone != "UTC" {
		t.Errorf("keys below: got amount %d and zone %q, want 7 and UTC", below.Price.Amount, below.At.Zone)
	}
}

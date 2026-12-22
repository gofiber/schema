package schema

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type ElemDims struct {
	Weight int `schema:"weight"`
}

type ElemAudit struct {
	By string `schema:"by"`
}

type ElemBase struct {
	*ElemAudit
	ID int `schema:"id"`
}

type elemLine struct {
	*ElemDims
	ElemBase
	SKU  string   `schema:"sku"`
	Qty  int      `schema:"qty,default:1"`
	Unit *string  `schema:"unit,default:pc"`
	Tags []string `schema:"tags,default:a|b"`
}

type ElemExtras struct {
	Extras []elemLine `schema:"extras"`
}

type elemOrder struct {
	ElemExtras
	First  elemLine     `schema:"first"`
	Lines  []elemLine   `schema:"lines"`
	PLines []*elemLine  `schema:"plines"`
	LinesP *[]elemLine  `schema:"linesp"`
	Groups []elemOrder  `schema:"groups"`
	Pairs  [][2]elemDef `schema:"pairs"`
}

type elemDef struct {
	Qty int `schema:"qty,default:1"`
}

// requireDefaulted fails unless l holds the defaults of an elemLine that no key
// set and has its embedded pointers allocated.
func requireDefaulted(t *testing.T, name string, l *elemLine) {
	t.Helper()
	if l == nil {
		t.Fatalf("%s: nil", name)
	}
	if l.ElemDims == nil || l.ElemAudit == nil {
		t.Errorf("%s: embedded pointers left nil: %v, %v", name, l.ElemDims, l.ElemAudit)
	}
	if l.Qty != 1 || l.Unit == nil || *l.Unit != "pc" || !slices.Equal(l.Tags, []string{"a", "b"}) {
		t.Errorf("%s: got qty %d, unit %v and tags %v, want the defaults", name, l.Qty, l.Unit, l.Tags)
	}
}

// An element of a slice of structs that the decoder makes and a key names takes
// its defaults, and has its embedded pointers allocated, as a struct held by
// value does. A key can name the element directly or on the way to another. The
// element can be behind a pointer element, or in a slice that is itself behind
// a pointer, in an element, or promoted from an embedded struct.
//
// An element that no key names, such as one a higher index leaves in between,
// stays zero. A nil pointer element stays nil, and no struct in an array is
// touched. A value that a key sends, zero included and in any spelling, takes
// the default's place.
func TestDefaultsInSliceElements(t *testing.T) {
	t.Parallel()
	keys := []string{
		"lines.1.sku", "lines.2.qty", "LINES.02.TAGS", "plines.1.sku", "linesp.0.id",
		"groups.1.lines.1.sku", "extras.0.qty", "ElemExtras.extras.1.qty",
	}
	values := []string{"x", "0", "c", "y", "7", "z", "0", "0"}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		var fromMap, fromPairs elemOrder
		fromMap.Pairs, fromPairs.Pairs = make([][2]elemDef, 1), make([][2]elemDef, 1)
		if err := d.Decode(&fromMap, pairsMap(keys, values)); err != nil {
			t.Fatal(err)
		}
		if err := d.DecodeValues(&fromPairs, keys, values); err != nil {
			t.Fatal(err)
		}
		for _, o := range []*elemOrder{&fromMap, &fromPairs} {
			if len(o.Lines) != 3 || len(o.PLines) != 2 || o.PLines[0] != nil || o.LinesP == nil || len(*o.LinesP) != 1 ||
				len(o.Groups) != 2 || len(o.Groups[1].Lines) != 2 || len(o.Extras) != 2 {
				t.Fatalf("decoded %+v", o)
			}
			for name, l := range map[string]*elemLine{
				"first": &o.First, "lines.1": &o.Lines[1], "plines.1": o.PLines[1],
				"linesp.0": &(*o.LinesP)[0], "groups.1.first": &o.Groups[1].First, "groups.1.lines.1": &o.Groups[1].Lines[1],
			} {
				requireDefaulted(t, name, l)
			}
			if !reflect.ValueOf(o.Lines[0]).IsZero() || !reflect.ValueOf(o.Groups[0]).IsZero() || !reflect.ValueOf(o.Groups[1].Lines[0]).IsZero() {
				t.Errorf("got %+v, %+v and %+v, want the elements no key names zero", o.Lines[0], o.Groups[0], o.Groups[1].Lines[0])
			}
			if l := o.Lines[2]; l.Qty != 0 || !slices.Equal(l.Tags, []string{"c"}) || l.Unit == nil || l.ElemDims == nil {
				t.Errorf("lines.2: got qty %d, tags %q and unit %v, want what was sent and the default unit", l.Qty, l.Tags, l.Unit)
			}
			if (*o.LinesP)[0].ID != 7 || o.Extras[0].Qty != 0 || o.Extras[1].Qty != 0 || o.Extras[1].Unit == nil {
				t.Errorf("got id %d and extras %+v, want what was sent", (*o.LinesP)[0].ID, o.Extras)
			}
			if o.Pairs[0][0].Qty != 0 {
				t.Errorf("pairs: got qty %d in an array element", o.Pairs[0][0].Qty)
			}
		}
	}
}

// A destination whose only defaults lie in the elements of a slice sets them
// too, also under ExactNames.
func TestDefaultsInSliceElementsAlone(t *testing.T) {
	t.Parallel()
	type item struct {
		Qty int    `schema:"qty,default:1"`
		SKU string `schema:"sku"`
	}
	type cart struct {
		Items []item `schema:"items"`
	}
	for _, exact := range []bool{false, true} {
		d := NewDecoder()
		d.ExactNames(exact)
		var c cart
		if err := d.Decode(&c, map[string][]string{"items.1.qty": {"0"}, "items.3.sku": {"x"}}); err != nil {
			t.Fatal(err)
		}
		if got := []int{c.Items[0].Qty, c.Items[1].Qty, c.Items[2].Qty, c.Items[3].Qty}; !slices.Equal(got, []int{0, 0, 0, 1}) {
			t.Errorf("exact=%v: got %v, want [0 0 0 1]", exact, got)
		}
	}
}

// An element that a key names ends up with the default wherever the same keys
// leave a struct held by value with it, and otherwise with what the keys send,
// whichever the spelling and entry point.
//
// Only an empty value without ZeroEmpty differs. It sets nothing. The
// destination then keeps the zero, as a key that names it holds the default
// back, while an element keeps the default it took when first named.
func TestDefaultsInSliceElementsMatchDestination(t *testing.T) {
	t.Parallel()
	type named struct {
		Qty  int    `schema:"qty,default:1"`
		Note string `schema:"note"`
	}
	type pair struct {
		First named   `schema:"first"`
		Lines []named `schema:"lines"`
	}
	tests := []struct {
		pairs     string // below "first." and "lines.0."
		zeroEmpty bool
		inOrder   bool // decoded only in the order given: a map has none
		want      int  // what both get
		element   int  // what the element gets, where it differs
	}{
		{pairs: "", want: 1},
		{pairs: "qty=0", want: 0},
		{pairs: "QTY=0", want: 0},
		{pairs: "qty=5", want: 5},
		{pairs: "qty=", zeroEmpty: true, want: 0},
		{pairs: "qty=5&QTY=", zeroEmpty: true, inOrder: true, want: 0},
		{pairs: "QTY=&qty=5", zeroEmpty: true, inOrder: true, want: 5},
		{pairs: "qty=", want: 0, element: 1},
	}
	for _, tc := range tests {
		d := NewDecoder()
		d.ZeroEmpty(tc.zeroEmpty)
		var src string
		for _, prefix := range []string{"first.", "lines.0.", "lines.00."} {
			if tc.pairs != "" && prefix != "lines.00." {
				src += "&" + prefix + strings.ReplaceAll(tc.pairs, "&", "&"+prefix)
			}
		}
		src += "&lines.0.note=n&lines.1.qty=9" // names the element, and grows the slice past it
		keys, values := splitPairs(strings.TrimPrefix(src, "&"))
		element := tc.want
		if tc.element != 0 {
			element = tc.element
		}
		for name, decode := range map[string]func(*pair) error{
			"Decode":       func(p *pair) error { return d.Decode(p, pairsMap(keys, values)) },
			"DecodeValues": func(p *pair) error { return d.DecodeValues(p, keys, values) },
		} {
			if tc.inOrder && name == "Decode" {
				continue
			}
			var p pair
			if err := decode(&p); err != nil {
				t.Fatal(err)
			}
			if p.First.Qty != tc.want || p.Lines[0].Qty != element || p.Lines[1].Qty != 9 {
				t.Errorf("%s %q, ZeroEmpty %v: got %d and %d, want %d and %d", name, tc.pairs, tc.zeroEmpty, p.First.Qty, p.Lines[0].Qty, tc.want, element)
			}
		}
	}

	// A padded index names the element as the plain one does.
	d := NewDecoder()
	var p pair
	if err := d.DecodeValues(&p, []string{"lines.00.qty", "lines.1.qty"}, []string{"0", "9"}); err != nil || p.Lines[0].Qty != 0 || p.Lines[1].Qty != 9 {
		t.Fatalf("got %+v, %v", p.Lines, err)
	}
}

// An element takes its defaults once, when a key first names it, so a zero that
// a key sends stays in any key order. That holds also after its slice, or the
// slice holding it, grew into another array. The elements no key names stay
// zero, and the caller's keep what they hold.
func TestDefaultsInSliceElementsOnceWhenNamed(t *testing.T) {
	t.Parallel()
	type item struct {
		Qty int    `schema:"qty,default:1"`
		SKU string `schema:"sku"`
	}
	type group struct {
		Items []item `schema:"items"`
	}
	type form struct {
		Lines  []item  `schema:"lines"`
		Groups []group `schema:"groups"`
	}
	keys := []string{"lines.1.qty", "lines.1.sku", "lines.500.sku", "groups.0.items.2.sku", "groups.5.items.0.sku", "groups.0.items.1.qty", "lines.0.sku"}
	values := []string{"0", "", "x", "y", "z", "0", "kept"}
	d := NewDecoder()
	d.ZeroEmpty(true)
	check := func(how string, f *form) {
		t.Helper()
		got := []item{f.Lines[0], f.Lines[1], f.Lines[2], f.Lines[500], f.Groups[0].Items[0], f.Groups[0].Items[1], f.Groups[0].Items[2], f.Groups[5].Items[0]}
		want := []item{{SKU: "kept"}, {}, {}, {1, "x"}, {}, {}, {1, "y"}, {1, "z"}}
		if !slices.Equal(got, want) || len(f.Groups[1].Items) != 0 {
			t.Fatalf("%s: got %+v, want %+v", how, got, want)
		}
	}
	for range 300 {
		f := form{Lines: []item{{SKU: "kept"}}}
		if err := d.Decode(&f, pairsMap(keys, values)); err != nil {
			t.Fatal(err)
		}
		check("Decode", &f)
	}
	for _, order := range [][]int{{0, 1, 2, 3, 4, 5, 6}, {6, 5, 4, 3, 2, 1, 0}, {2, 0, 4, 1, 6, 5, 3}} {
		k, v := make([]string, len(order)), make([]string, len(order))
		for i, j := range order {
			k[i], v[i] = keys[j], values[j]
		}
		f := form{Lines: []item{{SKU: "kept"}}}
		if err := d.DecodeValues(&f, k, v); err != nil {
			t.Fatal(err)
		}
		check(fmt.Sprint("DecodeValues ", order), &f)
	}
}

// Only the elements the decoder makes take defaults. Those the caller's slice
// held before keep what they hold, zeros included.
func TestDefaultsInSliceElementsLeaveCallersElements(t *testing.T) {
	t.Parallel()
	var o elemOrder
	o.Lines = []elemLine{{SKU: "kept"}}
	o.PLines = []*elemLine{{SKU: "kept"}, nil}
	if err := NewDecoder().Decode(&o, map[string][]string{"lines.1.sku": {"x"}, "plines.0.sku": {"y"}, "plines.1.sku": {"z"}}); err != nil {
		t.Fatal(err)
	}
	if l := o.Lines[0]; l.SKU != "kept" || l.Qty != 0 || l.Unit != nil || l.Tags != nil || l.ElemDims != nil {
		t.Errorf("lines.0: got %+v, want it as the caller left it", l)
	}
	if l := o.PLines[0]; l.SKU != "y" || l.Qty != 0 || l.Unit != nil || l.Tags != nil {
		t.Errorf("plines.0: got %+v, want it as the caller left it but for the key", l)
	}
	requireDefaulted(t, "lines.1", &o.Lines[1])
	requireDefaulted(t, "plines.1", o.PLines[1])
}

// selfText is an element that decodes itself from text. Keys set it whole, so
// it takes no defaults, whether a key names it or it is left in between.
type selfText struct {
	Text string `schema:"text,default:none"`
}

func (s *selfText) UnmarshalText(text []byte) error {
	s.Text = "text " + string(text)
	return nil
}

func TestDefaultsInSliceElementsDecodedWhole(t *testing.T) {
	t.Parallel()
	var s struct {
		Items []selfText `schema:"items"`
	}
	if err := NewDecoder().Decode(&s, map[string][]string{"items.1": {"x"}}); err != nil {
		t.Fatal(err)
	}
	if want := []selfText{{}, {Text: "text x"}}; !reflect.DeepEqual(s.Items, want) {
		t.Fatalf("got %+v, want %+v", s.Items, want)
	}
}

// A slice's record is charged before the slice first grows. Otherwise a growth
// that takes the rest of the budget would leave none for the record, and the
// key would be refused in only one order of the keys.
func TestDefaultsInSliceElementsRecordBeforeGrowth(t *testing.T) {
	t.Parallel()
	type wide struct {
		Pad  [16<<10 - 16]byte
		Qty  int `schema:"qty"`
		Note int `schema:"note,default:1"`
	}
	type form struct {
		Lines []wide `schema:"lines"`
	}
	d := NewDecoder()
	for _, keys := range [][]string{{"lines.500.qty", "lines.0.qty"}, {"lines.0.qty", "lines.500.qty"}} {
		var f form
		if err := d.DecodeValues(&f, keys, []string{"1", "1"}); err != nil {
			t.Fatalf("%v: %v", keys, err)
		}
		if f.Lines[0].Note != 1 || f.Lines[500].Note != 1 {
			t.Fatalf("%v: got notes %d and %d, want the defaults", keys, f.Lines[0].Note, f.Lines[500].Note)
		}
	}
}

// Setting an element's defaults counts toward the budget where it allocates,
// which is for the slice or pointer a default sets and for the value behind an
// embedded pointer. A key the budget has no room for is refused. Scalar
// defaults allocate nothing, so any number of named elements takes them.
func TestDefaultsInSliceElementsCountTowardBudget(t *testing.T) {
	t.Parallel()
	type scalars struct {
		A, B, C, D int    `schema:",default:1"`
		E, F, G    string `schema:",default:x"`
		H          bool   `schema:",default:true"`
	}
	type rows struct {
		Rows []struct {
			Items []scalars `schema:"items"`
		} `schema:"rows"`
	}
	src := map[string][]string{}
	for i := range 10 {
		for j := range maxParserIndex {
			src["rows."+strconv.Itoa(i)+".items."+strconv.Itoa(j)+".a"] = []string{"2"}
		}
	}
	var r rows
	if err := NewDecoder().Decode(&r, src); err != nil {
		t.Fatal(err)
	}
	for _, row := range r.Rows {
		for _, it := range row.Items {
			if it != (scalars{2, 1, 1, 1, "x", "x", "x", true}) {
				t.Fatalf("got %+v, want the defaults", it)
			}
		}
	}

	type Pad struct {
		Bytes [4 << 10]byte
	}
	type allocating struct {
		*Pad
		X    int     `schema:"x"`
		Tags []int64 `schema:"tags,default:1|2|3|4|5|6|7|8"`
		Unit *int64  `schema:"unit,default:7"`
	}
	type dst struct {
		Rows []struct {
			Items []allocating `schema:"items"`
		} `schema:"rows"`
	}
	// What each key's element allocates for its defaults: one key names one.
	per := int(reflect.TypeFor[Pad]().Size()) + 8*8 + elemAllocFloor
	keys, values := []string{}, []string{}
	for i := 0; len(keys)*per < 2*maxAllocBytes; i++ {
		keys, values = append(keys, rowsKey(i, "x")), append(values, "1")
	}
	var s dst
	err := NewDecoder().DecodeValues(&s, keys, values)
	var me MultiError
	if !errors.As(err, &me) || !errors.Is(me[keys[len(keys)-1]], errAllocLimit) || me[keys[0]] != nil {
		t.Fatalf("got %v, want the last key refused past the budget", err)
	}
	for i, row := range s.Rows[:1] {
		for j, it := range row.Items {
			if it.Pad == nil || len(it.Tags) != 8 || it.Unit == nil || *it.Unit != 7 {
				t.Fatalf("rows.%d.items.%d: got %+v, want its defaults", i, j, it)
			}
		}
	}
}

type RunTrail struct {
	Note string `schema:"note,default:n/a"`
	Seen bool   `schema:"seen,default:true"`
}

type RunAudit struct {
	*RunTrail
	By    string `schema:"by,default:system"`
	Level int    `schema:"level"`
}

type runMoney struct {
	Currency string  `schema:"currency,default:EUR"`
	Amount   float64 `schema:"amount,default:9.5"`
}

// runLine has a default of every kind an element takes. Some are scalars, one
// of them the zero value. One is in a struct held by value, and some lie behind
// an embedded pointer and behind another in it. One is a pointer and one a
// slice. Two more set nothing: one whose value does not convert, and one in a
// field that cannot be set.
type runLine struct {
	*RunAudit
	Unit   *string  `schema:"unit,default:pc"`
	SKU    string   `schema:"sku"`
	Tags   []string `schema:"tags,default:a|b"`
	Price  runMoney `schema:"price"`
	Qty    int      `schema:"qty,default:1"`
	Zero   int      `schema:"zero,default:0"`
	Bad    int      `schema:"bad,default:x"`
	hidden int      `schema:"hidden,default:9"`
	Active bool     `schema:"active,default:true"`
}

// The defaults that allocate nothing are copied into an element as a key names
// it, and the others are each element's own. An element can be made at a low
// index, past a thousand that stay zero, or behind a pointer. However it is
// made, it holds what a struct held by value does, and shares no pointer or
// slice with another.
func TestDefaultsInSliceElementsAreTheirOwn(t *testing.T) {
	t.Parallel()
	type order struct {
		First runLine    `schema:"first"`
		Short []runLine  `schema:"short"`
		Long  []runLine  `schema:"long"`
		Ptrs  []*runLine `schema:"ptrs"`
	}
	keys := []string{"short.2.sku", "short.5.sku", "long.1000.sku", "ptrs.3.sku", "ptrs.0.sku"}
	values := []string{"x", "x", "x", "x", "x"}
	d := NewDecoder()
	var fromMap, fromPairs order
	if err := d.Decode(&fromMap, pairsMap(keys, values)); err != nil {
		t.Fatal(err)
	}
	if err := d.DecodeValues(&fromPairs, keys, values); err != nil {
		t.Fatal(err)
	}
	for _, o := range []*order{&fromMap, &fromPairs} {
		want := o.First
		if want.RunAudit == nil || want.By != "system" || want.RunTrail == nil || want.Note != "n/a" || !want.Seen ||
			want.Unit == nil || *want.Unit != "pc" || !slices.Equal(want.Tags, []string{"a", "b"}) ||
			want.Price != (runMoney{"EUR", 9.5}) || want.Qty != 1 || want.Zero != 0 || want.Bad != 0 || want.hidden != 0 || !want.Active {
			t.Fatalf("the struct held by value: got %+v", want)
		}
		if len(o.Short) != 6 || len(o.Long) != maxParserIndex+1 || len(o.Ptrs) != 4 || o.Ptrs[1] != nil || o.Ptrs[2] != nil {
			t.Fatalf("got %d, %d and %d elements", len(o.Short), len(o.Long), len(o.Ptrs))
		}
		named := want
		named.SKU = "x"
		elems := map[string]*runLine{"ptrs.0": o.Ptrs[0], "ptrs.3": o.Ptrs[3], "short.2": &o.Short[2], "short.5": &o.Short[5], "long.1000": &o.Long[1000]}
		for _, l := range []runLine{o.Short[0], o.Short[4], o.Long[0], o.Long[999]} {
			if !reflect.ValueOf(l).IsZero() {
				t.Fatalf("got %+v, want an element no key names zero", l)
			}
		}
		audits, trails := map[*RunAudit]bool{want.RunAudit: true}, map[*RunTrail]bool{want.RunTrail: true}
		units, tags := map[*string]bool{want.Unit: true}, map[*string]bool{&want.Tags[0]: true}
		for name, l := range elems {
			if !reflect.DeepEqual(*l, named) {
				t.Fatalf("%s: got %+v, want %+v", name, *l, named)
			}
			if audits[l.RunAudit] || trails[l.RunTrail] || units[l.Unit] || tags[&l.Tags[0]] {
				t.Fatalf("%s shares a pointer or a slice with another element", name)
			}
			audits[l.RunAudit], trails[l.RunTrail], units[l.Unit], tags[&l.Tags[0]] = true, true, true, true
		}
		for _, name := range keys {
			if l := elems[strings.TrimSuffix(name, ".sku")]; l.SKU != "x" {
				t.Fatalf("%s: got %q", name, l.SKU)
			}
		}
	}
}

// An element allocates every pointer the walk would in a struct held by value.
// That includes one that is no embedded pointer of the plan's but lies on the
// way to a default, such as the one in an embedded struct that has a default
// option itself.
func TestDefaultsInSliceElementsAllocateOnTheWay(t *testing.T) {
	t.Parallel()
	type outer struct {
		DefaultsOuter
		Name string `schema:"name"`
	}
	var s struct {
		First  outer    `schema:"first"`
		Outers []outer  `schema:"outers"`
		Ptrs   []*outer `schema:"ptrs"`
	}
	src := map[string][]string{"outers.0.name": {"a"}, "outers.1.name": {"b"}, "outers.3.x": {"7"}, "ptrs.0.x": {"7"}}
	if err := NewDecoder().Decode(&s, src); err != nil {
		t.Fatal(err)
	}
	if s.First.DefaultsMid == nil || s.First.DefaultsDeep == nil || s.First.X != 5 {
		t.Fatalf("the struct held by value: got %+v", s.First)
	}
	if s.Outers[2].DefaultsMid != nil {
		t.Fatalf("element 2, which no key names: got %+v", s.Outers[2])
	}
	for i, o := range []outer{s.Outers[0], s.Outers[1], s.Outers[3], *s.Ptrs[0]} {
		want := 5
		if i >= 2 {
			want = 7
		}
		if o.DefaultsMid == nil || o.DefaultsDeep == nil || o.X != want {
			t.Fatalf("element %d: got %+v, want X %d behind both pointers", i, o, want)
		}
	}
	if s.Outers[0].DefaultsDeep == s.Outers[1].DefaultsDeep || s.Outers[0].DefaultsMid == s.Outers[1].DefaultsMid {
		t.Fatal("two elements share a pointer")
	}
}

// An allocation that the defaults make in a new element counts as at least
// elemAllocFloor toward the budget, because allocating a byte costs far more
// than a byte.
func TestDefaultsInSliceElementsCountAllocationsAtLeast(t *testing.T) {
	t.Parallel()
	type tiny struct {
		U *int8 `schema:"u,default:1"`
		X int8  `schema:"x"`
	}
	type dst struct {
		Rows []struct {
			Items []tiny `schema:"items"`
		} `schema:"rows"`
	}
	// Each key names an element of its own, and more of them than the floor
	// leaves room for, though their arrays and a byte each would fit.
	n := maxAllocBytes/elemAllocFloor + 1
	if n*(int(reflect.TypeFor[tiny]().Size())+1)*2 > maxAllocBytes {
		t.Fatalf("%d keys would fill the budget by the bytes they allocate alone", n)
	}
	keys, values := make([]string, n), make([]string, n)
	for i := range keys {
		keys[i], values[i] = rowsKey(i, "x"), "1"
	}
	var s dst
	err := NewDecoder().DecodeValues(&s, keys, values)
	var me MultiError
	if !errors.As(err, &me) || !errors.Is(me[keys[n-1]], errAllocLimit) || me[keys[0]] != nil {
		t.Fatalf("%d keys: got %.200v, want the last key refused past the budget", n, err)
	}
	for i, it := range s.Rows[0].Items {
		if it.U == nil || *it.U != 1 {
			t.Fatalf("rows.0.items.%d: got %+v, want its default", i, it)
		}
	}
}

// rowsKey is the i-th key of a form that names every element of rows.N.items
// once, below the field name. The highest index of a row comes first, so each
// row's array is made once, and what the keys allocate is what their elements
// do.
func rowsKey(i int, name string) string {
	row, idx := i/(maxParserIndex+1), maxParserIndex-i%(maxParserIndex+1)
	return "rows." + strconv.Itoa(row) + ".items." + strconv.Itoa(idx) + "." + name
}

// One key that names a high index makes a thousand elements, which take no
// defaults until a key names them.
func BenchmarkSliceGapDefaultsDecode(b *testing.B) {
	type line struct {
		SKU      string `schema:"sku"`
		Currency string `schema:"currency,default:EUR"`
		Qty      int    `schema:"qty,default:1"`
		Active   bool   `schema:"active,default:true"`
	}
	type order struct {
		Lines []line `schema:"lines"`
	}
	type book struct {
		Orders []order `schema:"orders"`
	}
	keys, values := make([]string, 16), make([]string, 16)
	for i := range keys {
		keys[i], values[i] = "orders."+strconv.Itoa(len(keys)-1-i)+".lines."+strconv.Itoa(maxParserIndex)+".sku", "x"
	}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		var bk book
		if err := d.DecodeValues(&bk, keys, values); err != nil {
			b.Fatal(err)
		}
	}
}

// A new element behind a pointer is allocated for its defaults, which counts
// toward the budget. With no room left for it the key is refused and the
// element stays nil, in a slice that the key grows as in one that the caller
// made.
func TestDefaultsInSliceElementsBehindPointersCountTowardBudget(t *testing.T) {
	t.Parallel()
	type row struct {
		Name string `schema:"name"`
		Size int    `schema:"size,default:7"`
		Pad  [2 << 10]byte
	}
	type dst struct {
		Nums []int64 `schema:"nums"`
		Rows []*row  `schema:"rows"`
	}
	// One value that leaves about a kilobyte of the budget: room for the
	// slice, not for an element.
	n := (maxAllocBytes - 1024) / int(reflect.TypeFor[int64]().Size())
	keys, values := []string{"nums", "rows.0.name"}, []string{strings.Repeat("1,", n-1) + "1", "a"}
	d := NewDecoder()
	for _, made := range []int{0, 1} {
		s := dst{Rows: make([]*row, made)}
		err := d.DecodeValues(&s, keys, values)
		if want := (MultiError{"rows.0.name": errAllocLimit}); !reflect.DeepEqual(err, want) || len(s.Nums) != n || len(s.Rows) != 1 || s.Rows[0] != nil {
			t.Fatalf("%d made, past the budget: got %.200v and %d elements, want %v and a nil element", made, err, len(s.Rows), want)
		}
		// With room left, the element is made and takes its default.
		s = dst{Rows: make([]*row, made)}
		if err := d.DecodeValues(&s, keys[1:], values[1:]); err != nil || len(s.Rows) != 1 || s.Rows[0] == nil || s.Rows[0].Name != "a" || s.Rows[0].Size != 7 {
			t.Fatalf("%d made: got %v and %+v, want the element with its default", made, err, s.Rows)
		}
	}
}

// A default of a named float type is set wherever its field lies, in the
// destination, in a new element, behind an embedded pointer or behind a pointer
// of its own.
func TestDefaultsOfNamedFloats(t *testing.T) {
	t.Parallel()
	type Ratio float32
	type Scale float64
	type Rates struct {
		Tax Ratio `schema:"tax,default:0.25"`
	}
	type line struct {
		*Rates
		Share Ratio  `schema:"share,default:0.5"`
		Zoom  Scale  `schema:"zoom,default:1.5"`
		Cut   *Ratio `schema:"cut,default:0.75"`
		Qty   int    `schema:"qty"`
	}
	type form struct {
		Lines []line  `schema:"lines"`
		Ptrs  []*line `schema:"ptrs"`
	}
	check := func(name string, l *line) {
		t.Helper()
		if l == nil || l.Rates == nil || l.Tax != 0.25 || l.Share != 0.5 || l.Zoom != 1.5 || l.Cut == nil || *l.Cut != 0.75 {
			t.Fatalf("%s: got %+v, want its defaults", name, l)
		}
	}
	d := NewDecoder()
	var l line
	if err := d.Decode(&l, map[string][]string{"qty": {"1"}}); err != nil {
		t.Fatal(err)
	}
	check("destination", &l)
	var f form
	if err := d.Decode(&f, map[string][]string{"lines.0.qty": {"1"}, "lines.1.qty": {"1"}, "ptrs.0.qty": {"1"}}); err != nil {
		t.Fatal(err)
	}
	check("lines.0", &f.Lines[0])
	check("lines.1", &f.Lines[1])
	check("ptrs.0", f.Ptrs[0])
	if f.Lines[0].Cut == f.Lines[1].Cut || f.Lines[0].Rates == f.Lines[1].Rates {
		t.Fatal("two elements share a pointer")
	}
}

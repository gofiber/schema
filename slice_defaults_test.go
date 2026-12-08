package schema

import (
	"errors"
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

// An element of a slice of structs that the decoder makes takes its defaults,
// and has its embedded pointers allocated, as a struct held by value does: one
// a key names, one an index above leaves in between, one behind a pointer
// element, one of a slice behind a pointer, of a slice in an element, and of a
// slice promoted from an embedded struct. A nil pointer element that no key
// names stays nil, no struct in an array is touched, and a value a key sends,
// zero included and in any spelling, takes the default's place.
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
				"first": &o.First, "lines.0": &o.Lines[0], "lines.1": &o.Lines[1], "plines.1": o.PLines[1],
				"linesp.0": &(*o.LinesP)[0], "groups.0.first": &o.Groups[0].First, "groups.1.first": &o.Groups[1].First,
				"groups.1.lines.0": &o.Groups[1].Lines[0], "groups.1.lines.1": &o.Groups[1].Lines[1],
			} {
				requireDefaulted(t, name, l)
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
	type cart struct {
		Items []elemDef `schema:"items"`
	}
	for _, exact := range []bool{false, true} {
		d := NewDecoder()
		d.ExactNames(exact)
		var c cart
		if err := d.Decode(&c, map[string][]string{"items.1.qty": {"0"}, "items.3.qty": {"5"}}); err != nil {
			t.Fatal(err)
		}
		if got := []int{c.Items[0].Qty, c.Items[1].Qty, c.Items[2].Qty, c.Items[3].Qty}; !slices.Equal(got, []int{1, 0, 1, 5}) {
			t.Errorf("exact=%v: got %v, want [1 0 1 5]", exact, got)
		}
	}
}

// An element takes the default under the keys that leave a struct held by value
// with it, and keeps what the keys send under the others, whichever spelling
// and entry point. Only an empty value without ZeroEmpty differs: it sets
// nothing, so the destination keeps the zero the key leaves, as a key that names
// it holds the default back, while an element keeps the default it was made with.
func TestDefaultsInSliceElementsMatchDestination(t *testing.T) {
	t.Parallel()
	type pair struct {
		First elemDef   `schema:"first"`
		Lines []elemDef `schema:"lines"`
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
		src += "&lines.1.qty=9" // grows the slice past the element the keys above name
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

// Only the elements the decoder makes take defaults: those the caller's slice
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

// Setting an element's defaults counts toward the budget where it allocates,
// the slice or pointer a default sets and the value behind an embedded pointer,
// and a key it has no room for is refused. Scalar defaults allocate nothing, so
// any number of elements takes them.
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
	per := int(reflect.TypeFor[allocating]().Size()+reflect.TypeFor[Pad]().Size()) + 8*8 + 8
	keys, values := []string{}, []string{}
	for i := 0; len(keys)*(maxParserIndex+1)*per < 2*maxAllocBytes; i++ {
		keys, values = append(keys, "rows."+strconv.Itoa(i)+".items."+strconv.Itoa(maxParserIndex)+".x"), append(values, "1")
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

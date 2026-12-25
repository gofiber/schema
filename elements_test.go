package schema

import (
	"errors"
	"math/rand/v2"
	"mime/multipart"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

// A required field of a struct in a slice is required of each element that a
// key names. Only the keys below that element provide it. An element that no
// key names, such as one a higher index leaves in between, is not checked.
func TestRequiredInSliceElements(t *testing.T) {
	t.Parallel()

	type item struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type order struct {
		Note   string    `schema:"note"`
		Items  []item    `schema:"items"`
		Extras []*item   `schema:"extras"`
		Gifts  *[]item   `schema:"gifts"`
		Links  []TextURL `schema:"links"`
		Ship   struct {
			Items []item `schema:"items"`
		} `schema:"ship"`
		Next *order `schema:"next"`
	}
	tests := []struct {
		name    string
		pairs   string
		missing []string
	}{
		{name: "no element", pairs: "note=x"},
		{name: "provided", pairs: "items.0.sku=a&items.0.qty=2&items.1.sku=b"},
		{name: "provided in another spelling", pairs: "ITEMS.00.SKU=a&items.0.qty=2"},
		{name: "missing", pairs: "items.0.qty=2", missing: []string{"items.0.sku"}},
		{name: "missing in one element", pairs: "items.0.sku=a&items.1.qty=2", missing: []string{"items.1.sku"}},
		{name: "missing in an element spelled otherwise", pairs: "items.0.sku=a&ITEMS.01.QTY=2", missing: []string{"items.1.sku"}},
		{name: "provided to another slice", pairs: "items.0.sku=a&ship.items.0.qty=2", missing: []string{"ship.items.0.sku"}},
		{name: "empty", pairs: "items.0.sku=", missing: []string{"items.0.sku"}},
		{name: "empty and qty", pairs: "items.0.sku=&items.0.qty=", missing: []string{"items.0.sku"}},
		{name: "bare element", pairs: "items.0=", missing: []string{"items.0.sku"}},
		{name: "elements no key names", pairs: "items.2.sku=a"},
		{name: "a row left out", pairs: "items.0.sku=a&items.2.sku=b"},
		{name: "pointer element", pairs: "extras.1.qty=2", missing: []string{"extras.1.sku"}},
		{name: "nil pointer elements", pairs: "extras.1.sku=a"},
		{name: "pointer to a slice", pairs: "gifts.1.qty=2", missing: []string{"gifts.1.sku"}},
		{name: "slice behind a pointer", pairs: "next.next.items.0.qty=2", missing: []string{"next.next.items.0.sku"}},
		{name: "element decoded whole", pairs: "links.0=https://example.org&items.0.sku=a"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			keys, values := splitPairs(tc.pairs)
			for _, zeroEmpty := range []bool{false, true} {
				d := NewDecoder()
				d.ZeroEmpty(zeroEmpty)
				for _, err := range []error{d.Decode(&order{}, pairsMap(keys, values)), d.DecodeValues(&order{}, keys, values)} {
					if len(tc.missing) > 0 {
						requireMissing(t, err, tc.missing...)
					} else if err != nil {
						t.Fatalf("ZeroEmpty %v: unexpected error: %v", zeroEmpty, err)
					}
				}
			}
		})
	}

	// With ZeroEmpty the key decoded last decides, as for a field of the destination.
	d := NewDecoder()
	d.ZeroEmpty(true)
	var got order
	requireMissing(t, d.DecodeValues(&got, []string{"items.0.sku", "ITEMS.0.sku"}, []string{"a", ""}), "items.0.sku")
	if err := d.DecodeValues(&got, []string{"ITEMS.0.sku", "items.0.sku"}, []string{"", "a"}); err != nil || got.Items[0].SKU != "a" {
		t.Fatalf("decoded %+v, %v", got, err)
	}
	// Without it an empty value leaves the field as it is.
	d = NewDecoder()
	got = order{}
	if err := d.DecodeValues(&got, []string{"items.0.sku", "ITEMS.0.sku"}, []string{"a", ""}); err != nil || got.Items[0].SKU != "a" {
		t.Fatalf("decoded %+v, %v", got, err)
	}
	// A key with no value at all names its element and provides nothing, as
	// one of the destination's does.
	for _, src := range []map[string][]string{{"items.0.sku": {}}, {"items.0.sku": {}, "items.0.qty": {"2"}}} {
		got = order{}
		requireMissing(t, d.Decode(&got, src), "items.0.sku")
		if len(got.Items) != 1 {
			t.Fatalf("decoded %d elements, want the one the key names", len(got.Items))
		}
	}
	requireMissing(t, d.Decode(&item{}, map[string][]string{"sku": {}}), "sku")
}

// An element's required keys are those its struct has as a destination. They
// cover promoted fields, the structs it holds and the fields in them, and its
// slices, maps and files. The keys that provide each of them there provide it
// here.
func TestRequiredInSliceElementsMatchesDestination(t *testing.T) {
	t.Parallel()

	type Maker struct {
		Country string `schema:"country,required"`
	}
	type part struct {
		Name string `schema:"name,required"`
	}
	type item struct {
		Maker
		Box struct {
			Width int `schema:"width,required"`
		} `schema:"box"`
		Case struct {
			Color string `schema:"color"`
		} `schema:"case,required"`
		Parts  []part                `schema:"parts,required"`
		Tags   map[string]string     `schema:"tags,required"`
		Manual *multipart.FileHeader `schema:"manual,required"`
		Token  string                `schema:"token,required"`
	}
	type order struct {
		Items []item `schema:"items"`
	}
	manual := []*multipart.FileHeader{{Filename: "manual.pdf"}}
	tests := []struct {
		name    string
		pairs   string
		file    string
		exact   bool
		zero    bool     // ZeroEmpty
		missing []string // in an element and in the destination, where "parts.1.name" is an element's too
	}{
		{name: "provided", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t&case.color=c", file: "manual"},
		{name: "provided in other spellings", pairs: "Maker.Country=x&BOX.WIDTH=1&Parts.00.Name=n&TAGS.k=v&TOKEN=t&CASE.Color=c", file: "Manual"},
		{name: "promoted field", pairs: "box.width=1&parts.0.name=n&tags.k=v&token=t&case.color=c", file: "manual", missing: []string{"Maker.country"}},
		{name: "field of a struct", pairs: "country=x&parts.0.name=n&tags.k=v&token=t&case.color=c", file: "manual", missing: []string{"box.width"}},
		{name: "struct", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t", file: "manual", missing: []string{"case"}},
		{name: "struct in another spelling", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t&CASE.Color=c", file: "manual"},
		{name: "slice", pairs: "country=x&box.width=1&tags.k=v&token=t&case.color=c", file: "manual", missing: []string{"parts"}},
		{name: "element of the slice", pairs: "country=x&box.width=1&parts.0.name=n&parts.1=&tags.k=v&token=t&case.color=c", file: "manual", missing: []string{"parts.1.name"}},
		{name: "map", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=&token=t&case.color=c", file: "manual", missing: []string{"tags"}},
		{name: "map after a field", pairs: "country=x&tags.k=v&box.width=1&parts.0.name=n&token=t&case.color=c", file: "manual"},
		{name: "empty entry after a field", pairs: "country=x&tags.k=&box.width=1&parts.0.name=n&token=t&case.color=c", file: "manual", missing: []string{"tags"}},
		{name: "empty entry with ZeroEmpty", pairs: "country=x&tags.k=&box.width=1&parts.0.name=n&token=t&case.color=c", file: "manual", zero: true, missing: []string{"tags"}},
		{name: "one of two entries with ZeroEmpty", pairs: "country=x&tags.k=v&tags.l=&box.width=1&parts.0.name=n&token=t&case.color=c", file: "manual", zero: true},
		{name: "file", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t&case.color=c&manual=text", missing: []string{"manual"}},
		{name: "exact names", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&token=t&case.color=c", file: "manual", exact: true},
		{name: "exact names refuse other spellings", pairs: "country=x&box.width=1&parts.0.name=n&tags.k=v&TOKEN=t&case.color=c", file: "manual", exact: true, missing: []string{"token"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			d := NewDecoder()
			d.ExactNames(tc.exact)
			d.ZeroEmpty(tc.zero)
			d.IgnoreUnknownKeys(tc.exact) // the spellings ExactNames refuses are unknown keys
			keys, values := splitPairs(tc.pairs)
			files := map[string][]*multipart.FileHeader{}
			if tc.file != "" {
				files[tc.file] = manual
			}
			requireMissingOrNone := func(err error, prefix string) {
				t.Helper()
				if len(tc.missing) == 0 {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				missing := make([]string, len(tc.missing))
				for i, key := range tc.missing {
					missing[i] = prefix + key
				}
				requireMissing(t, err, missing...)
			}
			requireMissingOrNone(d.Decode(&item{}, pairsMap(keys, values), files), "")
			requireMissingOrNone(d.DecodeValues(&item{}, keys, values, files), "")

			// The same keys below an element, after one that provides all.
			const prefix = "items.1."
			keys, values = splitPairs("items.0.country=x&items.0.box.width=1&items.0.parts.0.name=n&items.0.tags.k=v&items.0.token=t&items.0.case.color=c&" +
				prefix + strings.ReplaceAll(tc.pairs, "&", "&"+prefix))
			files = map[string][]*multipart.FileHeader{"items.0.manual": manual}
			if tc.file != "" {
				files[prefix+tc.file] = manual
			}
			requireMissingOrNone(d.Decode(&order{}, pairsMap(keys, values), files), prefix)
			requireMissingOrNone(d.DecodeValues(&order{}, keys, values, files), prefix)
		})
	}

	// Under ExactNames an untagged field and one tagged with its Go name are
	// two fields. Each is required of an element as it is of the destination.
	type twins struct {
		Token string `schema:",required"`
		Other string `schema:"Token,required"`
	}
	type twinOrder struct {
		Items []twins `schema:"items"`
	}
	d := NewDecoder()
	d.ExactNames(true)
	for _, pairs := range []string{"items.0.token=t", "items.0.Token=o"} {
		keys, values := splitPairs(pairs)
		requireMissing(t, d.Decode(&twinOrder{}, pairsMap(keys, values)), "items.0.Token")
		requireMissing(t, d.DecodeValues(&twinOrder{}, keys, values), "items.0.Token")
	}
	var got twinOrder
	keys, values := splitPairs("items.0.token=t&items.0.Token=o")
	if err := d.DecodeValues(&got, keys, values); err != nil || got.Items[0] != (twins{Token: "t", Other: "o"}) {
		t.Fatalf("decoded %+v, %v", got, err)
	}
}

// A required slice of an element's own struct would require an element of it in
// turn, without end. It is therefore not required of an element, and neither is
// one that leads back to it through another struct's. The destination still
// requires it. So does an element whose slice leads back only to another
// struct.
func TestRequiredInSliceElementsLeadingBack(t *testing.T) {
	t.Parallel()

	type tree struct {
		Name string `schema:"name,required"`
		Kids []tree `schema:"kids,required"`
	}
	type b struct {
		ID string `schema:"id,required"`
		As []struct {
			ID string `schema:"id,required"`
			Bs []b    `schema:"bs,required"`
		} `schema:"as,required"`
	}
	// The links of a chain lead back to one another, not to the chain.
	type link struct {
		Name  string `schema:"name"`
		Joins []struct {
			Links []link `schema:"links,required"`
		} `schema:"joins,required"`
	}
	type chains struct {
		Chains []struct {
			Name  string `schema:"name"`
			Links []link `schema:"links,required"`
		} `schema:"chains"`
	}
	d := NewDecoder()
	for _, tc := range []struct {
		dst     any
		pairs   string
		missing []string
	}{
		{dst: &chains{}, pairs: "chains.0.name=a", missing: []string{"chains.0.links"}},
		{dst: &chains{}, pairs: "chains.0.name=a&chains.0.links.0.name=b"},
		{dst: &chains{}, pairs: "chains.0.links.0.joins.0.links.0.name=c"},
		{dst: &link{}, pairs: "name=a", missing: []string{"joins"}},
		{dst: &tree{}, pairs: "name=a&kids.0.name=b"},
		{dst: &tree{}, pairs: "name=a&kids.0.name=b&kids.0.kids.0.name=c"},
		{dst: &tree{}, pairs: "name=a", missing: []string{"kids"}},
		{dst: &tree{}, pairs: "name=a&kids.0.kids.0.name=c", missing: []string{"kids.0.name"}},
		{dst: &b{}, pairs: "id=1&as.0.id=2"},
		{dst: &b{}, pairs: "id=1&as.0.id=2&as.0.bs.0.id=3"},
		{dst: &b{}, pairs: "id=1&as.0.bs.0.id=3", missing: []string{"as.0.id"}},
		{dst: &b{}, pairs: "id=1&as.0.id=2&as.0.bs.0.as.0.id=4", missing: []string{"as.0.bs.0.id"}},
	} {
		keys, values := splitPairs(tc.pairs)
		for _, err := range []error{d.Decode(tc.dst, pairsMap(keys, values)), d.DecodeValues(tc.dst, keys, values)} {
			if len(tc.missing) > 0 {
				requireMissing(t, err, tc.missing...)
			} else if err != nil {
				t.Fatalf("%T %s: unexpected error: %v", tc.dst, tc.pairs, err)
			}
		}
	}
}

// What a call records of the elements that keys name counts toward its budget.
// So do the required keys it reports missing for them.
func TestRequiredInSliceElementsCountTowardBudget(t *testing.T) {
	t.Parallel()

	// Elements of more required keys than one word of a bitset holds, and
	// more of them missing than a budget takes errors.
	const required = 70
	fields := make([]reflect.StructField, 0, required)
	for i := range required {
		fields = append(fields, reflect.StructField{
			Name: "F" + strconv.Itoa(i),
			Type: reflect.TypeFor[bool](),
			Tag:  reflect.StructTag(`schema:"f` + strconv.Itoa(i) + `,required"`),
		})
	}
	typ := reflect.StructOf([]reflect.StructField{{Name: "Items", Type: reflect.SliceOf(reflect.StructOf(fields)), Tag: `schema:"items"`}})
	keys, values := make([]string, maxParserIndex+1), make([]string, maxParserIndex+1)
	for i := range keys {
		keys[i] = "items." + strconv.Itoa(maxParserIndex-i)
	}
	d := NewDecoder()
	var multi MultiError
	if err := d.DecodeValues(reflect.New(typ).Interface(), keys, values); !errors.As(err, &multi) {
		t.Fatalf("got %v, want the required keys of the elements missing", err)
	}
	if n := len(multi); n < maxAllocBytes/512 || n >= required*len(keys) {
		t.Fatalf("%d of %d required keys reported missing, want what the budget takes", n, required*len(keys))
	}
	for key, err := range multi {
		if !errors.As(err, new(EmptyFieldError)) {
			t.Fatalf("%s: got %v, want it missing", key, err)
		}
	}
	// One missing past 64 is reported, and nothing once all are provided.
	keys, values = keys[:0], values[:0]
	for i := range 2 {
		for j := range required {
			if i == 1 && j == required-1 {
				continue
			}
			keys, values = append(keys, "items."+strconv.Itoa(i)+".f"+strconv.Itoa(j)), append(values, "true")
		}
	}
	requireMissing(t, d.DecodeValues(reflect.New(typ).Interface(), keys, values), "items.1.f"+strconv.Itoa(required-1))
	keys, values = append(keys, "items.1.f"+strconv.Itoa(required-1)), append(values, "true")
	if err := d.DecodeValues(reflect.New(typ).Interface(), keys, values); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The elements themselves leave room for twice these, but not with their records.
	type node struct {
		Name string `schema:"name,required"`
		Kids []node `schema:"kids"`
	}
	slices := maxAllocBytes / ((maxParserIndex + 1) * int(reflect.TypeFor[node]().Size())) / 2
	keys, values = keys[:0], values[:0]
	for i := range slices {
		keys, values = append(keys, "kids."+strconv.Itoa(i)+".name"), append(values, "x")
		for j := maxParserIndex; j >= 0; j-- {
			keys, values = append(keys, "kids."+strconv.Itoa(i)+".kids."+strconv.Itoa(j)+".name"), append(values, "x")
		}
	}
	err := d.DecodeValues(&node{}, keys, values)
	if !errors.As(err, &multi) || multi[keys[0]] != nil || !errors.Is(multi[keys[len(keys)-1]], errAllocLimit) {
		t.Fatalf("got %v, want the last key past the budget", err)
	}
}

// The state of the elements is reused from call to call, and each call sees
// only the elements its own keys name. The call before it may have named fewer,
// more than the state holds inline or than it keeps room for, as many with other
// checks provided, or them in another order. Calls running at once do not share
// the state.
func TestRequiredInSliceElementsReused(t *testing.T) {
	t.Parallel()

	type line struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty,required"`
	}
	type order struct {
		Lines []line `schema:"lines"`
	}
	type call struct {
		pairs   string
		missing []string
	}
	many := func(n int, backwards bool) call {
		var pairs, missing []string
		for i := range n {
			if backwards {
				i = n - 1 - i
			}
			at := "lines." + strconv.Itoa(i)
			pairs, missing = append(pairs, at+".sku=s"), append(missing, at+".qty")
		}
		return call{strings.Join(pairs, "&"), missing}
	}
	calls := []call{
		{"lines.0.sku=a&lines.1.qty=2", []string{"lines.0.qty", "lines.1.sku"}},
		{"lines.0.qty=1", []string{"lines.0.sku"}},
		many(20, false),
		{"lines.1.sku=a&lines.1.qty=1", nil},
		many(3, true),
		{"lines.2.sku=b", []string{"lines.2.qty"}},
		many(maxPooledElements, false),
		{"lines.1.sku=a&lines.0.qty=1", []string{"lines.1.qty", "lines.0.sku"}},
		many(20, true),
		{"lines.0.sku=b&lines.3.qty=1&lines.0.qty=2", []string{"lines.3.sku"}},
		many(2*maxPooledElements, false),
		{"lines.4.sku=a", []string{"lines.4.qty"}},
	}
	d := NewDecoder()
	run := func(t *testing.T) {
		t.Helper()
		for range 3 {
			for _, c := range calls {
				keys, values := splitPairs(c.pairs)
				var o order
				err := d.DecodeValues(&o, keys, values)
				if len(c.missing) == 0 {
					if err != nil {
						t.Fatalf("%s: unexpected error %v", c.pairs, err)
					}
					continue
				}
				requireMissing(t, err, c.missing...)
			}
		}
	}
	for i := range 4 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			run(t)
		})
	}
}

// A type with no required field in its slices' elements records nothing. One
// that has some records the elements of a form without allocating per element.
func TestRequiredInSliceElementsAllocations(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
	type line struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty,required"`
	}
	type plainLine struct {
		SKU string `schema:"sku"`
		Qty int    `schema:"qty"`
	}
	type order struct {
		Lines []line `schema:"lines"`
	}
	type plainOrder struct {
		Lines []plainLine `schema:"lines"`
	}
	// What a call records goes to a pool, which can lose it, and does so at random
	// under the race detector. So the least of several calls counts.
	least := func(decode func()) float64 {
		n := testing.AllocsPerRun(1, decode)
		for range 20 {
			n = min(n, testing.AllocsPerRun(1, decode))
		}
		return n
	}
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - test data
	d := NewDecoder()
	for i := range 12 {
		n := []int{3, 20, maxPooledElements}[i%3]
		var keys, values []string
		for i := range n {
			at := "lines." + strconv.Itoa(i)
			keys, values = append(keys, at+".sku", at+".qty"), append(values, "1", "1")
		}
		if i >= 3 { // or in no order
			r.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
		}
		plain := least(func() {
			var o plainOrder
			if err := d.DecodeValues(&o, keys, values); err != nil {
				t.Fatal(err)
			}
		})
		checked := least(func() {
			var o order
			if err := d.DecodeValues(&o, keys, values); err != nil {
				t.Fatal(err)
			}
		})
		if checked > plain {
			t.Fatalf("%d elements: %v allocations with required fields in them, %v without: want no more", n, checked, plain)
		}
	}
}

// An element is told apart, and named in errors, by the indexes of the fields
// and elements on its way, each of which can take more than a byte.
func TestRequiredInSliceElementsOfWideStructs(t *testing.T) {
	t.Parallel()

	wide := func(n int, last reflect.StructField) reflect.Type {
		fields := make([]reflect.StructField, 0, n+1)
		for i := range n {
			fields = append(fields, reflect.StructField{Name: "F" + strconv.Itoa(i), Type: reflect.TypeFor[string](), Tag: reflect.StructTag(`schema:"f` + strconv.Itoa(i) + `"`)})
		}
		return reflect.StructOf(append(fields, last))
	}
	elem := wide(200, reflect.StructField{Name: "Code", Type: reflect.TypeFor[string](), Tag: `schema:"code,required"`})
	typ := wide(300, reflect.StructField{Name: "Items", Type: reflect.SliceOf(elem), Tag: `schema:"items"`})
	d := NewDecoder()
	keys, values := splitPairs("items.5.code=a&items.500.f1=x&ITEMS.0500.F2=y&items.700.code=b&items.700.f3=z")
	for _, err := range []error{d.Decode(reflect.New(typ).Interface(), pairsMap(keys, values)), d.DecodeValues(reflect.New(typ).Interface(), keys, values)} {
		requireMissing(t, err, "items.500.code")
	}
}

// A slice promoted from an embedded struct, or through an embedded pointer, is
// one slice whichever spelling names it. Errors name its elements through the
// embedded struct, as the destination's required keys name promoted fields.
func TestRequiredInPromotedSliceElements(t *testing.T) {
	t.Parallel()

	type item struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type Extras struct {
		Items []item `schema:"items"`
	}
	type Ptr struct {
		Others []item `schema:"others"`
	}
	type order struct {
		Extras
		*Ptr
	}
	d := NewDecoder()
	for _, tc := range []struct {
		pairs   string
		missing []string
	}{
		{pairs: "items.0.qty=1&Extras.items.0.sku=a"},
		{pairs: "items.0.qty=1&EXTRAS.ITEMS.01.QTY=2", missing: []string{"Extras.items.0.sku", "Extras.items.1.sku"}},
		{pairs: "others.0.qty=1&Ptr.others.0.sku=a"},
		{pairs: "Ptr.others.2.qty=1&items.0.sku=a", missing: []string{"Ptr.others.2.sku"}},
	} {
		keys, values := splitPairs(tc.pairs)
		for _, err := range []error{d.Decode(&order{}, pairsMap(keys, values)), d.DecodeValues(&order{}, keys, values)} {
			if len(tc.missing) > 0 {
				requireMissing(t, err, tc.missing...)
			} else if err != nil {
				t.Fatalf("%s: unexpected error: %v", tc.pairs, err)
			}
		}
	}
}

// A key whose index decode refuses, being past MaxSize, names no element. It
// reports only its index, and no required field of an element it never made.
func TestRequiredInSliceElementsPastMaxSize(t *testing.T) {
	t.Parallel()
	type line struct {
		Sku string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type order struct {
		Lines []line `schema:"lines"`
	}
	d := NewDecoder()
	d.MaxSize(5)
	for _, there := range []int{0, 60} { // so many elements the destination has already
		for _, keys := range [][]string{{"lines.50.qty"}, {"lines.0.sku", "lines.50.qty"}, {"lines.0.sku", "lines.50.qty", "lines.50.qty", "lines.1.sku", "lines.1.qty", "lines.0.qty"}} {
			values := slices.Repeat([]string{"1"}, len(keys))
			for name, err := range map[string]error{
				"Decode":       d.Decode(&order{Lines: make([]line, there)}, pairsMap(keys, values)),
				"DecodeValues": d.DecodeValues(&order{Lines: make([]line, there)}, keys, values),
			} {
				if errs, _ := errors.AsType[MultiError](err); len(errs) != 1 || errs["lines.50.qty"] == nil {
					t.Errorf("%s of %q into %d elements: got %v, want the index error of lines.50.qty alone", name, keys, there, err)
				}
			}
		}
	}
}

// What the defaults walk allocates counts toward the budget that errors for the
// missing required keys of slice elements also draw on. After a walk the budget
// refused there is no room left for them, so the call returns the walk's error
// alone.
func TestRequiredInSliceElementsCountAfterDefaultsWalk(t *testing.T) {
	t.Parallel()
	type item struct {
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty"`
	}
	type node struct {
		L, R  *node
		Name  string
		Tags  []string `schema:"tags,default:a|b|c|d|e|f|g|h|i|j|k|l|m|n|o|p|q|r|s|t|u|v|w|x|y|z"`
		Items []item   `schema:"items"`
	}
	// Each key makes one node more, and the walk a slice of 26 strings in each:
	// twice as many nodes as the budget has room to default.
	tags := 26 * int(reflect.TypeFor[string]().Size())
	n := 2 * maxAllocBytes / (tags + int(reflect.TypeFor[node]().Size()))
	keys, values := make([]string, 0, n+1), make([]string, 0, n+1)
	keys, values = append(keys, "items.0.qty"), append(values, "1")
	for i := range n {
		var key []byte
		for j := i + 2; j > 1; j >>= 1 {
			key = append(key, "lr"[j&1], '.')
		}
		keys, values = append(keys, string(key)+"name"), append(values, "x")
	}
	err := NewDecoder().DecodeValues(&node{}, keys, values)
	if want := (MultiError{"default-Tags": errAllocLimit}); !reflect.DeepEqual(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}

	// With room left, the element's missing key is reported.
	requireMissing(t, NewDecoder().DecodeValues(&node{}, keys[:1], values[:1]), "items.0.sku")
}

type madeRow struct {
	ID  string `schema:"id,required"`
	Qty int    `schema:"qty"`
}

type MadeEmb struct {
	Emb []madeRow `schema:"emb"`
}

type MadePtr struct {
	Ptr []madeRow `schema:"ptr"`
}

type madeOuter struct {
	Rows []madeRow `schema:"rows"`
}

// madeDeep is more than a spent budget has room to allocate.
type madeDeep struct {
	Rows []madeRow `schema:"rows"`
	Pad  [2 << 10]byte
}

type madeForm struct {
	MadeEmb
	*MadePtr
	PRows *[]madeRow  `schema:"prows"`
	Named *madeOuter  `schema:"named"`
	Nums  []int64     `schema:"nums"`
	Rows  []madeRow   `schema:"rows"`
	Ptrs  []*madeRow  `schema:"ptrs"`
	Outer []madeOuter `schema:"outer"`
	Deep  []*madeDeep `schema:"deep"`
}

// An element's required keys are reported only if the element was made. A key
// the budget refuses before it gets to its element says so itself, and names no
// element that anything could be missing from. That holds wherever the slice
// lies, even in an element that was not made itself, and whether it holds
// structs or pointers to them. The same key with room left makes the element,
// and the element's missing key is then reported.
func TestRequiredInSliceElementsNeverMade(t *testing.T) {
	t.Parallel()

	// One value that leaves about a kilobyte of the budget: room for what a
	// key records and for a pointer on its way, not for a thousand elements.
	n := (maxAllocBytes - 1024) / int(reflect.TypeFor[int64]().Size())
	filler := strings.Repeat("1,", n-1) + "1"
	d := NewDecoder()
	for _, tc := range []struct{ key, missing string }{
		{"rows.1000.qty", "rows.1000.id"},
		{"ptrs.1000.qty", "ptrs.1000.id"},
		{"prows.1000.qty", "prows.1000.id"},
		{"emb.1000.qty", "MadeEmb.emb.1000.id"},
		{"ptr.1000.qty", "MadePtr.ptr.1000.id"},
		{"outer.0.rows.1000.qty", "outer.0.rows.1000.id"},
		{"named.rows.1000.qty", "named.rows.1000.id"},
		{"deep.0.rows.1000.qty", "deep.0.rows.1000.id"},
	} {
		// Made: its required key is missing.
		requireMissing(t, d.Decode(&madeForm{}, map[string][]string{tc.key: {"1"}}), tc.missing)
		requireMissing(t, d.DecodeValues(&madeForm{}, []string{tc.key}, []string{"1"}), tc.missing)

		// Never made: the key is refused, and that is all.
		var f madeForm
		err := d.DecodeValues(&f, []string{"nums", tc.key}, []string{filler, "1"})
		if want := (MultiError{tc.key: errAllocLimit}); !reflect.DeepEqual(err, want) {
			t.Fatalf("%s past the budget: got %.200v, want %v", tc.key, err, want)
		}
		if len(f.Nums) != n || len(f.Rows) != 0 || len(f.Ptrs) != 0 || len(f.Emb) != 0 {
			t.Fatalf("%s past the budget: decoded %d numbers and %d, %d and %d elements", tc.key, len(f.Nums), len(f.Rows), len(f.Ptrs), len(f.Emb))
		}
	}

	// What a call keeps of its elements counts before the first is recorded:
	// with less left than that takes, though enough for the element and its
	// record, the key is refused and nothing is made.
	n = (maxAllocBytes - int(reflect.TypeFor[elementChecks]().Size())/2) / int(reflect.TypeFor[int64]().Size())
	var f madeForm
	err := d.DecodeValues(&f, []string{"nums", "rows.0.qty"}, []string{strings.Repeat("1,", n-1) + "1", "1"})
	if want := (MultiError{"rows.0.qty": errAllocLimit}); !reflect.DeepEqual(err, want) || len(f.Nums) != n || len(f.Rows) != 0 {
		t.Fatalf("rows.0.qty past the budget: got %.200v with %d numbers and %d elements, want %v", err, len(f.Nums), len(f.Rows), want)
	}

	// A nil pointer element that the budget left no room to allocate was not
	// made either, although its slice is long enough to hold it.
	type big struct {
		ID  string `schema:"id,required"`
		Pad [maxAllocBytes]byte
	}
	var s struct {
		Bigs []*big `schema:"bigs"`
	}
	err = d.Decode(&s, map[string][]string{"bigs.0.pad": {"1"}})
	var me MultiError
	if !errors.As(err, &me) || len(me) != 1 || me["bigs.0.pad"] == nil || len(s.Bigs) != 1 || s.Bigs[0] != nil {
		t.Fatalf("got %.200v with %d elements, want the key refused alone", err, len(s.Bigs))
	}
}

// An element is passed over only for something that shows it was never made. An
// identity that leads somewhere it should not leaves the element to be
// reported. One for a field the metadata does not hold is named as Go names the
// field.
func TestRequiredInSliceElementsIdentity(t *testing.T) {
	t.Parallel()

	type row struct {
		ID string `schema:"id,required"`
	}
	type form struct {
		Name   string `schema:"name"`
		Rows   []row  `schema:"rows"`
		Hidden []row  `schema:"-"`
	}
	id := func(field, index int) string {
		return string(appendElementID(nil, []pathHop{{index: []int{field}}}, index))
	}
	v := reflect.ValueOf(&form{Rows: make([]row, 2), Hidden: make([]row, 1)}).Elem()
	for _, tc := range []struct {
		id   string
		made bool
	}{
		{id(1, 1), true},
		{id(1, 2), false}, // past the slice's length
		{id(2, 0), true},
		{id(0, 0), true}, // a string is no slice: not shown missing
		{id(7, 0), true}, // no such field: not shown missing
		{"\x00\x00", true},
		{"\x00", true},
		{id(1, 300)[:3], false}, // cut off within the index
	} {
		if got := elementMade(v, tc.id); got != tc.made {
			t.Errorf("elementMade(%q) = %v, want %v", tc.id, got, tc.made)
		}
	}
	c := NewDecoder().cache
	info := c.get(v.Type())
	before := ""
	for index := range maxParserIndex + 1 {
		one := id(1, index)
		if one <= before {
			t.Errorf("the identity of element %d does not come after that of the one before", index)
		}
		before = one
		if got, want := elementName(c, info, one), "rows."+strconv.Itoa(index); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := elementName(c, info, id(1, 300)[:3]); got != "rows.129" { // cut off, it leads somewhere else
		t.Errorf("got %q for an identity cut off", got)
	}
	if got := elementName(c, info, id(2, 0)); got != "Hidden.0" {
		t.Errorf("got %q, want the Go name of a field the metadata leaves out", got)
	}
}

// A key that ends at an element, with an empty value, sets nothing, with or
// without ZeroEmpty. It does name the element, so the element's required keys
// are checked. It also leaves what other keys put there, so a required key that
// was provided stays provided, whichever of the two comes first.
func TestRequiredInSliceElementsBareKey(t *testing.T) {
	t.Parallel()

	type Dims struct {
		Weight int `schema:"weight"`
	}
	type line struct {
		*Dims
		SKU string `schema:"sku,required"`
		Qty int    `schema:"qty,default:1"`
	}
	type inner struct {
		ID  string `schema:"id,required"`
		Qty int    `schema:"qty"`
	}
	type outer struct {
		Rows []inner `schema:"rows"`
	}
	type form struct {
		Lines []line  `schema:"lines"`
		Ptrs  []*line `schema:"ptrs"`
		Outer []outer `schema:"outer"`
	}
	for _, zeroEmpty := range []bool{false, true} {
		d := NewDecoder()
		d.ZeroEmpty(zeroEmpty)
		for _, pairs := range []string{"lines.0.sku=A&lines.0=", "lines.0=&lines.0.sku=A", "ptrs.0.sku=A&ptrs.0=", "ptrs.0=&ptrs.0.sku=A"} {
			keys, values := splitPairs(pairs)
			var f form
			if err := d.DecodeValues(&f, keys, values); err != nil {
				t.Fatalf("ZeroEmpty %v, %s: %v", zeroEmpty, pairs, err)
			}
			l := f.Ptrs
			if len(f.Lines) > 0 {
				l = []*line{&f.Lines[0]}
			}
			if len(l) != 1 || l[0] == nil || l[0].SKU != "A" || l[0].Qty != 1 || l[0].Dims == nil {
				t.Fatalf("ZeroEmpty %v, %s: got %+v, want the element as the other key left it", zeroEmpty, pairs, l)
			}
		}

		// Alone, it makes the element with its defaults, and nothing provides
		// the required key.
		var f form
		requireMissing(t, d.DecodeValues(&f, []string{"lines.0"}, []string{""}), "lines.0.sku")
		if len(f.Lines) != 1 || f.Lines[0].Qty != 1 || f.Lines[0].Dims == nil {
			t.Fatalf("ZeroEmpty %v: got %+v, want the element with its defaults", zeroEmpty, f.Lines)
		}

		// One below an element named so stays where it is, with what it is missing.
		f = form{}
		keys, values := splitPairs("outer.0.rows.1.qty=1&outer.0=")
		requireMissing(t, d.DecodeValues(&f, keys, values), "outer.0.rows.1.id")
		if len(f.Outer) != 1 || len(f.Outer[0].Rows) != 2 || f.Outer[0].Rows[1].Qty != 1 {
			t.Fatalf("ZeroEmpty %v: got %+v, want the inner element kept", zeroEmpty, f.Outer)
		}
	}
}

// A converter may reconfigure the decoder that runs it. The keys after that can name elements
// by other metadata than those before, and the elements on both sides miss what they would by
// the one configuration or the other.
func TestRequiredInSliceElementsReconfigured(t *testing.T) {
	t.Parallel()

	type trigger struct{ S string }
	type row struct {
		Forms, Alone, Have, These string `schema:"-"` //nolint:unused // so that the others are further on

		On trigger `schema:"on" form:"on"`
		B  string  `schema:"b" form:"b,required"`
		A  string  `schema:"a,required" form:"a,required"`
		C  string  `schema:"c,required" form:"c,required"`
	}
	type request struct {
		On   trigger `schema:"on" form:"on"`
		Rows []row   `schema:"rows" form:"rows"`
	}
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - test data
	for round := range 2000 {
		tags := []string{"schema", "form"}
		if r.IntN(2) == 0 {
			slices.Reverse(tags)
		}
		d := NewDecoder()
		d.RegisterConverter(trigger{}, func(s string) reflect.Value {
			d.SetAliasTag(tags[1])
			return reflect.ValueOf(trigger{S: s})
		})
		keys, rows := []string(nil), 1+r.IntN(4)
		for i := range rows {
			for _, field := range r.Perm(4)[:1+r.IntN(4)] {
				keys = append(keys, "rows."+strconv.Itoa(i)+"."+[]string{"on", "a", "b", "c"}[field])
			}
		}
		if r.IntN(2) == 0 {
			r.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
		}
		if r.IntN(2) == 0 {
			keys = slices.Insert(keys, r.IntN(len(keys)+1), "on")
		}
		d.SetAliasTag(tags[0])
		if r.IntN(2) == 0 { // the call starts with a list that it knows
			_ = d.Decode(new(request), map[string][]string{"rows.0.a": {"1"}}) //nolint:errcheck // others are missing
		}
		values := slices.Repeat([]string{"1"}, len(keys))
		var err error
		if round%2 == 0 {
			err = d.DecodeValues(new(request), keys, values)
		} else {
			err = d.Decode(new(request), pairsMap(keys, values))
		}
		errs, _ := errors.AsType[MultiError](err)
		for i := range rows {
			for _, field := range []string{"a", "b", "c"} {
				key := "rows." + strconv.Itoa(i) + "." + field
				if sent := slices.Contains(keys, key); sent && errs[key] != nil || !sent && errs[key] == nil && field != "b" {
					t.Fatalf("%q, %q: got error %v, which is wrong for %s", tags, keys, err, key)
				}
			}
		}
	}
}

// A key that the budget has no room to record leaves its field alone, in the first row of a
// list as in others. The rows are there already, so the keys take room for nothing else.
func TestRequiredInSliceElementsPastTheBudget(t *testing.T) {
	t.Parallel()

	keys := []string{"rows.0.qty", "rows.1.qty", "rows.1.id", "rows.2.id", "rows.2.qty", "rows.0.id"}
	recorded := map[int]bool{} // how many of the rows
	for left := range 1000 {
		dst, n := checkedTree{Rows: make([]checkedLeaf, 3)}, 0
		errs, _ := errors.AsType[MultiError](decodeWithin(NewDecoder(), &dst, left, keys, slices.Repeat([]string{"1"}, len(keys)), nil))
		for i, row := range dst.Rows {
			at := "rows." + strconv.Itoa(i)
			if n += row.Qty; (row.Qty == 1) != (errs[at+".qty"] == nil) || (row.ID == "1") != (errs[at+".id"] == nil) {
				t.Fatalf("%d bytes left: row %d is %+v with the errors %v", left, i, row, errs)
			}
		}
		recorded[n] = true
	}
	if len(recorded) != 4 {
		t.Errorf("the budget had room for these numbers of rows: %v, want 0 to 3", recorded)
	}
}

// With ZeroEmpty, a key without a value for a struct on the way to a list takes back what the
// keys before it provided, but not what those after it do. The keys of a map can come in any
// order.
func TestRequiredListsTakenBack(t *testing.T) {
	t.Parallel()

	type box struct {
		Lines []checkedTree `schema:"lines"`
	}
	type order struct {
		Box *box `schema:"box,required"`
	}
	type orders struct {
		Items []order `schema:"items"`
	}
	d := NewDecoder()
	d.ZeroEmpty(true)
	src := map[string][]string{"items.0.box.lines.0.rows.0.id": {"1"}, "items.0.box.lines.1.rows.0.id": {"1"}, "items.0.box": nil}
	for _, keys := range [][]string{
		{"items.0.box", "items.0.box.lines.0.rows.0.id", "items.0.box.lines.1.rows.0.id"},
		{"items.0.box.lines.0.rows.0.id", "items.0.box", "items.0.box.lines.1.rows.0.id"},
		{"items.0.box.lines.0.rows.0.id", "items.0.box.lines.1.rows.0.id", "items.0.box"},
	} {
		for range 2 { // the second time with the lists known
			var dst orders
			c := decodeCall{dst: &dst, base: unsafe.Pointer(&dst), info: d.cache.get(reflect.TypeFor[orders]())}
			var grow growTracker
			for _, key := range keys {
				_ = d.decodeMap(&c, &grow, map[string][]string{key: src[key]}, nil) //nolint:errcheck // there is none
			}
			errs := c.elems.missing(d.cache, c.info, c.v(), nil, &grow)
			if got, want := errs["items.0.box"] != nil, keys[2] == "items.0.box"; got != want {
				t.Errorf("%q: the box is missing: %v, want %v (%v)", keys, got, want, errs)
			}
			c.elems.release()
		}
	}
}

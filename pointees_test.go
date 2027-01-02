package schema

import (
	"errors"
	"maps"
	"mime/multipart"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestRequiredBehindNamedPointer(t *testing.T) {
	t.Parallel()
	type phone struct {
		Number *int   `schema:"number,required"`
		Label  string `schema:"label"`
	}
	type person struct {
		Name string                `schema:"name,required"`
		Note string                `schema:"note"`
		Work *phone                `schema:"work"`
		Home phone                 `schema:"home"`
		Scan *multipart.FileHeader `schema:"scan"`
	}
	type Shared struct {
		Backup *phone `schema:"backup"`
	}
	type form struct {
		*Shared
		ID      string  `schema:"id"`
		Owner   *person `schema:"owner"`
		Contact struct {
			Phone *phone `schema:"phone"`
		} `schema:"contact"`
		Spare *phone    `schema:"spare"`
		Lines []*person `schema:"lines"`
	}
	d := NewDecoder()
	for _, tc := range []struct {
		name string
		keys []string
		want []string
	}{
		{"no key names it", []string{"id"}, nil},
		{"all there", []string{"owner.note", "owner.name", "owner.home.number"}, nil},
		{"missing", []string{"owner.note"}, []string{"owner.home.number", "owner.name"}},
		{"in another case", []string{"OWNER.note", "owner.NAME", "Owner.Home.Number"}, nil},
		{"behind two", []string{"owner.name", "owner.home.number", "owner.work.label"}, []string{"owner.work.number"}},
		{"only the inner one", []string{"owner.work.number"}, []string{"owner.home.number", "owner.name"}},
		{"in a struct held by value", []string{"contact.phone.label"}, []string{"contact.phone.number"}},
		{"promoted", []string{"backup.label"}, []string{"Shared.backup.number"}},
		{"in an element", []string{"lines.1.name", "lines.1.home.number", "lines.1.work.label"}, []string{"lines.1.work.number"}},
	} {
		src := map[string][]string{}
		for _, key := range tc.keys {
			src[key] = []string{"1"}
		}
		check := func(how string, err error) {
			t.Helper()
			var multi MultiError
			errors.As(err, &multi)
			if got := slices.Sorted(maps.Keys(multi)); !slices.Equal(got, tc.want) {
				t.Errorf("%s, %s: errors for %q, want %q", tc.name, how, got, tc.want)
			}
			for key, err := range multi {
				if (err != EmptyFieldError{Key: key}) { //nolint:errorlint // it is not wrapped
					t.Errorf("%s, %s: %s: %#v, want an EmptyFieldError", tc.name, how, key, err)
				}
			}
		}
		check("Decode", d.Decode(&form{}, src))
		check("DecodeValues", d.DecodeValues(&form{}, tc.keys, slices.Repeat([]string{"1"}, len(tc.keys))))
	}

	// An empty value provides nothing, and only a key that names the struct asks for its fields.
	if err := d.DecodeValues(&form{}, []string{"owner.name", "owner.home.number"}, []string{"", "1"}); err == nil || err.Error() != "owner.name is empty" {
		t.Errorf("an empty value: %v", err)
	}
	if err := d.DecodeValues(&form{Spare: &phone{}}, []string{"id"}, []string{"1"}); err != nil {
		t.Errorf("a struct that no key names: %v", err)
	}
}

func TestRequiredFileBehindNamedPointer(t *testing.T) {
	t.Parallel()
	type identity struct {
		Kind string                `schema:"kind"`
		Scan *multipart.FileHeader `schema:"scan,required"`
	}
	type form struct {
		Identity *identity `schema:"identity"`
	}
	d := NewDecoder()
	scan := map[string][]*multipart.FileHeader{"identity.scan": {{Filename: "a"}}}
	for name, decode := range map[string]func(files map[string][]*multipart.FileHeader) error{
		"Decode": func(files map[string][]*multipart.FileHeader) error {
			return d.Decode(&form{}, map[string][]string{"identity.kind": {"passport"}}, files)
		},
		"DecodeValues": func(files map[string][]*multipart.FileHeader) error {
			return d.DecodeValues(&form{}, []string{"identity.kind"}, []string{"passport"}, files)
		},
	} {
		if err := decode(scan); err != nil {
			t.Errorf("%s with the file: %v", name, err)
		}
		if err := decode(nil); err == nil || err.Error() != "identity.scan is empty" {
			t.Errorf("%s without the file: %v", name, err)
		}
	}
}

func TestRequiredPointerLeadingBack(t *testing.T) {
	t.Parallel()
	type node struct {
		Name string `schema:"name,required"`
		Next *node  `schema:"next,required"`
	}
	d := NewDecoder()
	if err := d.DecodeValues(&node{}, []string{"name", "next.name"}, []string{"a", "b"}); err != nil {
		t.Errorf("a struct that requires itself: %v", err)
	}
	if err := d.DecodeValues(&node{}, []string{"name", "next.next.name"}, []string{"a", "b"}); err == nil || err.Error() != "next.name is empty" {
		t.Errorf("a name left out: %v", err)
	}

	type item struct {
		Kid *struct {
			Items []struct {
				Name string `schema:"name"`
			} `schema:"items,required"`
			Name string `schema:"name"`
		} `schema:"kid,required"`
	}
	if err := d.DecodeValues(&item{}, []string{"kid.items.0.name"}, []string{"a"}); err != nil {
		t.Errorf("a required list behind a required pointer: %v", err)
	}
}

func TestRequiredPointersInACircle(t *testing.T) {
	t.Parallel()
	type last struct {
		Name string `schema:"name"`
	}
	type second struct {
		Last *last   `schema:"last,required"`
		Same *second `schema:"same,required"`
	}
	type first struct {
		Second *second `schema:"second,required"`
	}
	type form struct {
		First *first `schema:"first"`
	}
	d := NewDecoder()
	if err := d.DecodeValues(&form{}, []string{"first.second.last.name"}, []string{"a"}); err != nil {
		t.Errorf("a struct that requires one that requires itself: %v", err)
	}
	if err := d.DecodeValues(&form{}, []string{"first.second.same.last.name"}, []string{"a"}); err == nil || err.Error() != "first.second.last is empty" {
		t.Errorf("the required struct left out: %v", err)
	}
}

// Ancestor embeds itself, so that the decoder takes the embedded pointer as a named one.
type Ancestor struct {
	*Ancestor `schema:"parent"`
	Name      string `schema:"name,required"`
	Note      string `schema:"note"`
}

func TestRequiredBehindEmbeddedPointerToItself(t *testing.T) {
	t.Parallel()
	if err := NewDecoder().DecodeValues(&Ancestor{}, []string{"name", "parent.note"}, []string{"a", "x"}); err == nil || err.Error() != "parent.name is empty" {
		t.Errorf("the name of the parent left out: %v", err)
	}
}

func TestRequiredBehindNamedPointerWithZeroEmpty(t *testing.T) {
	t.Parallel()
	type person struct {
		Name string `schema:"name,required"`
	}
	type form struct {
		Owner *person `schema:"owner"`
	}
	d := NewDecoder()
	d.ZeroEmpty(true)
	for range 50 { // the map yields the keys in any order
		var f form
		err := d.Decode(&f, map[string][]string{"owner.name": {"Alice"}, "owner.NAME": {""}})
		if (err == nil) != (f.Owner.Name != "") {
			t.Fatalf("name %q with error %v", f.Owner.Name, err)
		}
	}
}

// A key that Decode does not get to the struct by asks for nothing in it, and an error that ends
// the decode is returned as it is.
func TestRequiredBehindNamedPointerNotReached(t *testing.T) {
	t.Parallel()
	type custom [1]int
	type person struct {
		Name string `schema:"name,required"`
		Note custom `schema:"note"`
	}
	type form struct {
		Owner  *person `schema:"owner"`
		hidden *person
	}
	d := NewDecoder()
	d.RegisterConverter(custom{}, func(string) reflect.Value { panic(errors.ErrUnsupported) })
	f := form{}
	if err := d.DecodeValues(&f, []string{"hidden.name"}, []string{""}); err != nil || f.hidden != nil {
		t.Errorf("a field that cannot be set: %v", err)
	}
	if err := d.DecodeValues(&f, []string{"owner.note"}, []string{"x"}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("a converter that panics: %v", err)
	}
}

// The structs that many keys name must not cost more than what they lead to may.
//
// Not parallel, as TotalAlloc counts the allocations of every running test.
func TestRequiredBehindNamedPointerIsBounded(t *testing.T) {
	type node struct {
		Name  string `schema:"n"`
		Need  string `schema:"r,required"`
		Left  *node  `schema:"l"`
		Right *node  `schema:"x"`
	}
	for _, count := range []int{300, 2000} {
		keys, values := make([]string, count), make([]string, count)
		for i := range keys {
			for bit := range 11 {
				keys[i] += []string{"l.", "x."}[i>>bit&1]
			}
			keys[i], values[i] = keys[i]+strings.Repeat("l.", 50)+"n", "v"
		}
		d := NewDecoder()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := d.DecodeValues(&node{}, keys, values)
		runtime.ReadMemStats(&after)
		var empty EmptyFieldError
		if multi := (MultiError{}); !errors.As(err, &multi) || !errors.As(multi["l.r"], &empty) && count == 300 {
			t.Errorf("%d keys: no error for a field left out", count)
		}
		if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 6*maxAllocBytes {
			t.Errorf("%d keys allocated %d bytes, want at most %d", count, allocated, 6*maxAllocBytes)
		}
	}
}

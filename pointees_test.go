package schema

import (
	"errors"
	"maps"
	"mime/multipart"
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

// The structs that a few long keys name must not cost more than what they lead to may.
//
// Not parallel, as TotalAlloc counts the allocations of every running test.
func TestRequiredBehindNamedPointerIsBounded(t *testing.T) {
	type node struct {
		Name string `schema:"n"`
		Need string `schema:"r,required"`
		Next *node  `schema:"x"`
	}
	d := NewDecoder()
	keys, values := make([]string, 200), make([]string, 200)
	for i := range keys {
		keys[i], values[i] = strings.Repeat("x.", 100+i)+"n", "v"
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	err := d.DecodeValues(&node{}, keys, values)
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Error("no error for the fields left out")
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 3*maxAllocBytes {
		t.Errorf("allocated %d bytes, want at most %d", allocated, 3*maxAllocBytes)
	}
}

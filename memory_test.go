package schema

import (
	"mime/multipart"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// roomForm has lists in many places, and other fields that take memory.
type roomForm struct {
	N       int                   `schema:"n"`
	M       int                   `schema:"m"`
	Attrs   map[string]int        `schema:"attrs"`
	Labels  map[string]string     `schema:"labels"`
	Lists   map[string][]string   `schema:"lists"`
	Rows    []roomForm            `schema:"rows"`
	Links   []*roomForm           `schema:"links"`
	Texts   []plainText           `schema:"texts"`
	Whole   []*plainText          `schema:"whole"`
	Lens    []textLen             `schema:"lens"`
	LenPtrs []*textLen            `schema:"lenptrs"`
	Amounts []formAmount          `schema:"amounts"` // has a converter
	Ptr     *[]roomForm           `schema:"ptr"`
	Tags    []string              `schema:"tags"`
	More    []string              `schema:"more"`
	Ints    []int                 `schema:"ints"`
	Ptrs    []*int                `schema:"ptrs"`
	Names   []*string             `schema:"names"`
	File    *multipart.FileHeader `schema:"file"`
	At      time.Time             `schema:"at"`
	Times   []time.Time           `schema:"times"`
	Box     struct {
		N int `schema:"n"`
	} `schema:"box"`
	Sub struct {
		N    int        `schema:"n"`
		Rows []roomForm `schema:"rows"`
	} `schema:"sub"`
}

// plainText unmarshals itself without an allocation of its own.
type plainText struct{ n int }

func (p *plainText) UnmarshalText(text []byte) error {
	p.n += len(text)
	return nil
}

// textLen is a number that does so too. Its lists take several values of one key.
type textLen int

func (l *textLen) UnmarshalText(text []byte) error {
	*l += textLen(len(text))
	return nil
}

// keysOfRows returns the keys of rows. In pattern, # stands for the number of a row.
func keysOfRows(pattern string, rows ...int) (keys []string) {
	for _, row := range rows {
		keys = append(keys, strings.Fields(strings.ReplaceAll(pattern, "#", strconv.Itoa(row)))...)
	}
	return keys
}

// The values of a list take one allocation. What more there is comes from texts that must be
// copied, of which those next to each other share allocations of up to 512 bytes, and from
// pointers, of which up to 512 to numbers share one.
func TestAllocations(t *testing.T) { //nolint:paralleltest // leastAllocated counts the allocations of every running test
	for _, tt := range []struct {
		keys   string
		times  int
		value  string
		allocs uint64
		bytes  uint64 // or 0 if that is no matter
	}{
		{"lens", 1, "1", 2, 0},
		{"lens", 16, strings.Repeat("1", 32), 1 + 1, 16*8 + 512},
		{"lens", 17, strings.Repeat("1", 32), 1 + 2, 144 + 512 + 32},
		{"lens", 40, strings.Repeat("1", 32), 1 + 3, 40*8 + 512 + 512 + 256},
		{"lens", 3, strings.Repeat("1", 600), 1 + 3, 0},
		{"lenptrs", 40, strings.Repeat("1", 32), 1 + 3 + 40, 0},
		{"ptrs", 3, "1", 2, 0},
		{"ptrs", sliceBudget / 8, "1", 2 + 1, 0}, // and what so many keys name
		{"names", 3, "1", 1 + 3, 0},
		{"tags more ints", 2, "1", 3, 0},
		{"tags more ints", 8, "1", 3, 0},
		{"tags more ints", 9, "1", 3 + 1, 0}, // to collect the values
		{"tags more ints", 80, "1", 3 + 1, 0},
		{"tags more ints", 300, "1", 3 + 3, 0}, // and to link the pairs
	} {
		d := NewDecoder()
		keys := slices.Repeat(strings.Fields(tt.keys), tt.times)
		values := slices.Repeat([]string{tt.value}, len(keys))
		var got roomForm
		allocs, bytes := leastAllocated(func() {
			got = roomForm{}
			if err := d.DecodeValues(&got, keys, values); err != nil {
				t.Fatal(err)
			}
		})
		if allocs != tt.allocs || tt.bytes > 0 && strconv.IntSize == 64 && bytes > tt.bytes {
			t.Errorf("%d times %s: %d allocations of %d bytes, want %d of %d", tt.times, tt.keys, allocs, bytes, tt.allocs, tt.bytes)
		}
	}
}

// An error takes no more allocations if the key comes again, or if other keys come between. A
// value that is not one for its field is converted only once, whichever way the field is reached.
func TestErrorsAllocateOnce(t *testing.T) { //nolint:paralleltest // leastAllocated counts the allocations of every running test
	allocs := func(keys, value string) int {
		d, fields := NewDecoder(), strings.Fields(keys)
		values := slices.Repeat([]string{"1"}, len(fields))
		for i, key := range fields {
			fields[i] = strings.TrimSuffix(key, "!")
			if key != fields[i] {
				values[i] = value
			}
		}
		times, _ := leastAllocated(func() { _ = d.DecodeValues(new(roomForm), fields, values) }) //nolint:errcheck // the errors are what counts
		return int(times)                                                                        //nolint:gosec // G115 - a small number
	}
	repeated := strings.Repeat(" nosuch x.y", 80)
	for keys, once := range map[string]string{
		"n" + repeated:               "n nosuch x.y",
		"rows.0.n" + repeated:        "rows.0.n nosuch x.y",
		"rows.0.n rows.0.x rows.0.x": "rows.0.n rows.0.x",
		"n! rows.0.n m! rows.1.n":    "n! m! rows.0.n rows.1.n",
	} {
		if got, want := allocs(keys, "x7"), allocs(once, "x7"); got != want {
			t.Errorf("%.40s: %d allocations, want %d as for %s", keys, got, want, once)
		}
	}
	parsing, _ := leastAllocated(func() { _, _ = parseInteger[int]("x7") })
	for _, keys := range []string{"n! m!", "n! box.n!", "n! rows.0.m!", "n! rows.0.box.n! rows.0.n", "n! rows.0.n rows.0.m!", "n! rows.0.n rows.1.m! rows.2.n", "n! links.0.n links.0.m!", "n! sub.rows.0.n!"} {
		one := strings.Replace(keys, "n!", "n", 1)
		if got, want := allocs(keys, "x7"), allocs(one, "x7")+1+int(parsing); got != want { //nolint:gosec // G115 - a small number
			t.Errorf("%s: %d allocations, want %d", keys, got, want)
		}
	}
}

// halfText is half of what a call may allocate.
type halfText [maxAllocBytes / 2]byte

func (*halfText) UnmarshalText([]byte) error { return nil }

// QuarterEmb is a quarter of that, which each element that embeds a pointer to one gets.
type QuarterEmb struct {
	Pad [maxAllocBytes / 4]byte `schema:"-"`
}

// What keys allocate counts toward one limit, whichever way each is decoded. A key that needs
// more than is left is refused, and those after it are decoded.
func TestAllocationsUpToTheLimit(t *testing.T) {
	t.Parallel()

	type hidden struct {
		Lines []struct {
			*QuarterEmb
			X int `schema:"x"`
		} `schema:"lines"`
	}
	type form struct {
		*hidden
		A     *halfText   `schema:"a"`
		B     *halfText   `schema:"b"`
		List  []*halfText `schema:"list"`
		Grade *formGrade  `schema:"grade"`
		Name  *string     `schema:"name"`
		Ints  []uint64    `schema:"ints"`
		Reals []float64   `schema:"reals"`
		Ptrs  []*uint64   `schema:"ptrs"`
		Rows  []struct {
			N   uint8                     `schema:"n"`
			Pad [maxAllocBytes/4 - 1]byte `schema:"-"`
		} `schema:"rows"`
	}
	quarter := strings.Repeat(",", maxAllocBytes/4/8-1)
	for _, tt := range []struct{ query, refused string }{
		{"a=x&b=x", ""},
		{"a=x&b=x&grade=1", "grade"},
		{"grade=1&a=x&b=x", "b"},
		{"list=x&grade=1", ""},
		{"list=x&list=x&grade=1", "list"},
		{"a=x&list=x&grade=1", "list"},
		{"a=x&ints=Q&reals=Q", ""},
		{"a=x&ints=Q&reals=Q&name=x", "name"},
		{"a=x&name=x&ints=Q&reals=Q", "reals"},
		{"a=x&ints=1&ints=Q&reals=Q", "reals"}, // the first tells that there is no list
		{"a=x&ints=1&ints=Q&ints=1&reals=1,Q", "reals"},
		{"a=x&ints=Q&ptrs=1&reals=Q", "reals"},
		{"a=x&rows.2.n=1&name=x", "rows.2.n"},
		{"a=x&rows.0.n=1&rows.1.n=1&ints=1", "ints"},
		{"rows.0.n=1&ints=Q&reals=Q&rows.1.n=1", ""},
		{"rows.0.n=1&name=x&rows.4.n=1", "rows.4.n"},
		{"ints=1&ints=F&ints=1", ""},
		{"ints=1&ints=F&ints=1&name=x", "name"},
		{"a=x&lines.1.x=1", ""},
		{"a=x&lines.1.x=1&lines.0.x=1&name=x", "lines.0.x"}, // whose defaults do not fit
	} {
		// Q is a list that takes a quarter, and F one that takes all but two numbers.
		keys, values := splitPairs(strings.NewReplacer("Q", quarter, "F", strings.Repeat("0,", maxAllocBytes/8-3)+"0").Replace(tt.query))
		var want error
		if tt.refused != "" {
			want = MultiError{tt.refused: errAllocLimit}
		}
		if err := NewDecoder().DecodeValues(&form{hidden: new(hidden)}, keys, values); !reflect.DeepEqual(err, want) {
			t.Errorf("%s: errors %#v, want %#v", tt.query, err, want)
		}
	}

	// Nor are the defaults behind a pointer exempt. These are a string, two numbers in a list,
	// and one of two bytes.
	need := int(unsafe.Sizeof("")) + 2 + 2
	for left := need - 3; left < need+3; left++ {
		dst := defaultsForm{Far: new(defaultsFar)}
		if err := decodeWithin(NewDecoder(), &dst, left, []string{"qty"}, []string{"1"}, nil); (err == nil) != (left >= need) || (err == nil) != (dst.Far.Grade != nil) {
			t.Errorf("%d bytes left for defaults: got %+v and error %v", left, *dst.Far, err)
		}
	}
}

// What an UnmarshalText does with its text shows neither in the other texts nor in the request.
// A list is set at once, or not at all if a value fails, whose place among all values the error
// has.
func TestTextsAreCopies(t *testing.T) {
	t.Parallel()

	keys, values := splitPairs("bytes.many=ab&bytes.many&bytes.many=cd&bytes.ptrs=ef&bytes.ptrs=gh&bytes.one=ij&bytes.ptr=kl")
	sent := slices.Clone(values)
	for i, value := range sent {
		sent[i] = strings.Clone(value)
	}
	got, want := customForm{}, custom[formBytes]{
		One: formBytes("IJ!"), Ptr: new(formBytes("KL!")), Many: []formBytes{formBytes("AB!"), formBytes("CD!")}, Ptrs: []*formBytes{new(formBytes("EF!")), new(formBytes("GH!"))},
	}
	d := NewDecoder()
	if err := d.DecodeValues(&got, keys, values); err != nil || !reflect.DeepEqual(got.Bytes, want) || !slices.Equal(values, sent) {
		t.Errorf("got %q and error %v, want %q; the request has %q now, and had %q", got.Bytes.Many, err, want.Many, values, sent)
	}
	err := d.DecodeValues(&got, []string{"bytes.many", "bytes.many", "bytes.many"}, []string{"ab", "", "too long"})
	if conv := conversionErrorAt(t, err, "bytes.many"); conv.Index != 2 || !reflect.DeepEqual(got.Bytes, want) {
		t.Errorf("got an error for value %d and %q, want one for 2 and %q", conv.Index, got.Bytes.Many, want.Many)
	}
}

package schema

import (
	"math/rand/v2"
	"mime/multipart"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// roomForm has lists in each place where the pairs can tell how long they get, and other
// fields that take memory.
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

// listAt returns the list of v that the keys which start with way go through.
func listAt(v reflect.Value, way string) reflect.Value {
	for name := range strings.SplitSeq(way, ".") {
		if i, err := strconv.Atoi(name); err == nil {
			v = reflect.Indirect(v.Index(i))
		} else if v.Kind() == reflect.Map {
			v = v.MapIndex(reflect.ValueOf(name))
		} else {
			v = reflect.Indirect(v.FieldByName(strings.ToUpper(name[:1]) + name[1:]))
		}
	}
	return v
}

// A list gets just the room for its rows if the pairs tell which those are. They do if they
// follow one another, or for a list of the destination wherever they are. Otherwise the list
// grows as it does key by key, to twice what it needs.
func TestRoomOfLists(t *testing.T) {
	t.Parallel()

	first := "rows.0.n rows.0.m "
	for _, tt := range []struct {
		keys, list string
		room       int
		maxSize    int
		exact      bool
	}{
		{keys: "rows.0.n", list: "rows", room: 1},
		{keys: "rows.4.n rows.4.m", list: "rows", room: 5},
		{keys: "rows.4.n rows.4.m rows.2.m rows.0.m", list: "rows", room: 5},
		{keys: first + "rows.5.m", list: "rows", room: 6},
		{keys: first + "rows.5.M", list: "rows", room: 6},
		{keys: first + "rows.5.M", list: "rows", room: 2, exact: true},
		{keys: first + "n", list: "rows", room: 1},
		{keys: first + "rowsx.5.m", list: "rows", room: 1},
		{keys: first + "a b c rows.5.m", list: "rows", room: 6},
		{keys: first + "a b c rows.5.m rows.6.m d e", list: "rows", room: 7}, // for 1, then for 7
		{keys: first + "rows.5.nosuch", list: "rows", room: 2},
		{keys: first + "rows.5", list: "rows", room: 6}, // for 2, then for 6
		{keys: first + "rows.5 a", list: "rows", room: 6},
		{keys: first + "rows.5.m", list: "rows", room: 2, maxSize: 4},
		{keys: first + "rows.5.m", list: "rows", room: 6, maxSize: 5},
		{keys: first + "rows.3.m rows.9.m a b c", list: "rows", room: 4, maxSize: 6},
		{keys: first + "rows.1001.m", list: "rows", room: 2, maxSize: 5000},
		{keys: first + "rows.05.m a", list: "rows", room: 12},
		{keys: first + "rows.05.m", list: "rows", room: 6},
		{keys: first + "rows.05.m", list: "rows", room: 2, exact: true},
		{keys: first + "a rows.02.m rows.03.m rows.07.m b", list: "rows", room: 16}, // for 1, 6 and 16
		{keys: first + "rows.1.m ROWS.2.m Rows.3.m ROWS.6.m", list: "rows", room: 7},

		{keys: "links.1.n LINKS.2.n texts.1 TEXTS.2 whole.1 WHOLE.2 times.1 rows.1.n a rows.5.n a", list: "rows", room: 6},
		{keys: "links.1.n LINKS.2.n Links.6.n texts.1 TEXTS.2 whole.1 WHOLE.2 times.1 rows.1.n a rows.5.n a", list: "rows", room: 12}, // one name more than a call has places for

		{keys: "sub.rows.0.n", list: "sub.rows", room: 1},
		{keys: "sub.rows.2.n sub.rows.4.n sub.n", list: "sub.rows", room: 5},
		{keys: "rows.0.rows.4.n", list: "rows.0.rows", room: 5},
		{keys: "rows.1.rows.0.n rows.1.rows.2.n rows.1.rows.3.n rows.2.rows.7.n", list: "rows.1.rows", room: 4},
		{keys: "rows.1.rows.3.n rows.1.rows.0.n rows.1.rows.4.n", list: "rows.1.rows", room: 5},
		{keys: "rows.1.rows.0.n rows.1.rows.1.nosuch rows.1.rows.4.n", list: "rows.1.rows", room: 5},
		{keys: "rows.1.rows.0.n rows.1.rows.4.nosuch", list: "rows.1.rows", room: 1},
		{keys: "rows.1.rows.0.n rows.1.rows.4.ATTRS.k", list: "rows.1.rows", room: 5},
		{keys: "rows.1.rows.0.n rows.1.rows.4.ATTRS.k", list: "rows.1.rows", room: 1, exact: true},
		{keys: "rows.1.rows.0.n rows.1.rows.3.n rows.1.rows.9.n", list: "rows.1.rows", room: 4, maxSize: 6},
		{keys: "rows.1.n rows.1.attrs.k rows.1.attrs.l rows.1.rows.4.n rows.1.rows.5.n rows.1.rows.6.n", list: "rows.1.rows", room: 7},
		{keys: "rows.1.rows.0.n rows.1.n rows.1.rows.1.n rows.1.attrs.k", list: "rows.1.rows", room: 4},
		{keys: "rows.1.rows.0.n rows.1.n rows.1.rows.1.n rows.1.n", list: "rows.1.rows", room: 2}, // no pair is left
		{keys: "rows.1.rows.0.n rows.1.rows.02.n rows.1.rows.3.n", list: "rows.1.rows", room: 6},
		{keys: "rows.1.rows.0.rows.0.n rows.1.rows.0.rows.1.n rows.1.rows.0.rows.2.n", list: "rows.1.rows.0.rows", room: 3},
		{keys: "rows.1.rows.0.rows.0.n rows.1.rows.1.rows.0.n rows.1.rows.2.rows.0.n", list: "rows.1.rows", room: 4},

		{keys: "texts.0 texts.9", list: "texts", room: 10},
		{keys: "texts.0 texts.9.", list: "texts", room: 2},
		{keys: "texts.0 texts.9.n texts.7", list: "texts", room: 8},
		{keys: "texts.0 a texts.3 b texts.9. c d", list: "texts", room: 8},
		{keys: "rows.0.texts.2 rows.0.texts.5", list: "rows.0.texts", room: 6},

		{keys: "ptr.0.n ptr.0.m", list: "ptr", room: 2},
		{keys: "ptr.0.n ptr.1.n ptr.2.n", list: "ptr", room: 6},
		{keys: "rows.0.ptr.4.n rows.0.ptr.4.m", list: "rows.0.ptr", room: 5},

		{keys: "lens lens= lens", list: "lens", room: 3}, // also for an empty value, which it skips
		{keys: "lens= lens=", list: "lens", room: 0},
		{keys: "amounts amounts amounts", list: "amounts", room: 3},
		{keys: "ints ints=2,3 ints=4,,5 ints", list: "ints", room: 7},
		{keys: "lists.a", list: "lists.a", room: 1},
	} {
		d := NewDecoder()
		d.IgnoreUnknownKeys(true)
		d.ExactNames(tt.exact)
		if tt.maxSize > 0 {
			d.MaxSize(tt.maxSize)
		}
		d.RegisterConverter(formAmount(0), func(string) reflect.Value { return reflect.ValueOf(1) })
		keys, values := strings.Fields(tt.keys), []string(nil)
		for i, key := range keys {
			name, value, found := strings.Cut(key, "=")
			if !found {
				value = "1"
			}
			keys[i], values = name, append(values, value)
		}
		var got roomForm
		_ = d.DecodeValues(&got, keys, values) //nolint:errcheck // some are refused
		if room := listAt(reflect.ValueOf(got), tt.list).Cap(); room != tt.room {
			t.Errorf("%s, MaxSize %d, ExactNames %v: %s got room for %d, want %d", tt.keys, tt.maxSize, tt.exact, tt.list, room, tt.room)
		}
	}

	for name, order := range map[string]func(rows []int) (keys []string){
		"in order":      func(rows []int) []string { return keysOfRows("rows.#.n rows.#.m", rows...) },
		"last to first": func(rows []int) []string { slices.Reverse(rows); return keysOfRows("rows.#.n rows.#.m", rows...) },
		"as text": func(rows []int) []string {
			return slices.Sorted(slices.Values(keysOfRows("rows.#.n rows.#.m", rows...)))
		},
		"by column":   func(rows []int) []string { return append(keysOfRows("rows.#.n", rows...), "rows.0.m") },
		"with others": func(rows []int) []string { return keysOfRows("rows.#.n links.#.n", rows...) },
		"spelled in two": func(rows []int) []string {
			return append(keysOfRows("rows.#.n", rows[:1]...), keysOfRows("ROWS.#.n", rows[1:]...)...)
		},
		"in no order": func(rows []int) []string {
			rand.New(rand.NewPCG(1, 2)).Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] }) //nolint:gosec // G404 - test data
			return keysOfRows("rows.#.n rows.#.m", rows...)
		},
	} {
		for _, n := range []int{2, 3, 7, 12, 40, 300, 1001} {
			keys := order(upTo(n))
			var got roomForm
			if err := NewDecoder().DecodeValues(&got, keys, slices.Repeat([]string{"1"}, len(keys))); err != nil {
				t.Fatal(err)
			}
			if len(got.Rows) != n || cap(got.Rows) != n || len(got.Links) > 0 && cap(got.Links) != n {
				t.Errorf("%d rows %s: got %d with room for %d, and for %d links", n, name, len(got.Rows), cap(got.Rows), cap(got.Links))
			}
		}
	}
}

// upTo returns the numbers from 0 to n-1.
func upTo(n int) []int {
	rows := make([]int, n)
	for i := range rows {
		rows[i] = i
	}
	return rows
}

// keysOfRows returns the keys of rows. In pattern, # stands for the number of a row.
func keysOfRows(pattern string, rows ...int) (keys []string) {
	for _, row := range rows {
		keys = append(keys, strings.Fields(strings.ReplaceAll(pattern, "#", strconv.Itoa(row)))...)
	}
	return keys
}

// Lists take one allocation, whatever else the rows have. What more there is comes from texts
// that must be copied, of which those next to each other share allocations of up to 512 bytes,
// and from pointers, of which up to 512 to numbers share one.
func TestAllocations(t *testing.T) { //nolint:paralleltest // leastAllocated counts the allocations of every running test
	at, long := "2001-02-03T04:05:06Z", "attrs."+strings.Repeat("x", 13)+"#"
	for _, tt := range []struct {
		keys   string
		rows   int
		value  string
		allocs uint64 // with the maps there already, if keys name entries
		bytes  uint64 // or 0 if that is no matter
	}{
		{"rows.#.n rows.#.m", 1, "1", 1, 0},
		{"rows.#.n rows.#.m", 100, "1", 1, 0},
		{"rows.#.n", 20, "1", 1, 0},
		{"rows.#.at", 20, at, 1, 0},
		{"rows.#.x rows.#.n rows.#.m", 20, "1", 1, 0},
		{"rows.#.n rows.#.x rows.#.m", 20, "1", 1, 0},
		{"rows.#.n rows.#.m rows.#. rows.#.rows", 20, "1", 1, 0},
		{"rows.#.x rows.#.x.0.n x.#.n", 20, "1", 0, 0},
		{"links.#.n links.#.m", 20, "1", 1 + 20, 0},
		{"links.#.n.x links.#.n links.#.box.x links.#.a links.#.b links.#.c", 20, "1", 1 + 20, 0},
		{"texts.#", 20, "1", 1 + 20, 0},
		{"whole.#", 20, "1", 1 + 2*20, 0},
		{"rows.0.texts.#", 20, "1", 2 + 20, 0},
		{"times.#", 20, at, 1, 0},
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
		{"tags more ints", 10, "1", 3, 0},
		{"tags more ints", maxPooledValues, "1", 3, 0},
		{"tags more ints", maxPooledValues + 1, "1", 3 + 1, 0}, // to collect the values
		{"tags more ints", 300, "1", 3 + 3, 0},                 // and to link the pairs
		{"rows.#.attrs.a rows.#.attrs.b", 3, "1", 6, 0},
		{"attrs.a#", 3, "1", 3, 0}, // too few to look for more
		{"attrs.a#", 4, "1", 1, 16},
		{"labels.a#", 4, "1", 1, 16},
		{"lists.a#", 3, "1", 3 + 3, 0}, // and the lists
		{"lists.a#", 4, "1", 1 + 4, 0},
		{long + "00 " + long + "01 " + long + "02 " + long + "03", 8, "1", 1, 512},
		{long + "00 " + long + "01 " + long + "02 " + long + "03", 9, "1", 2, 512 + 64},
		{"attrs.a# attrs.b# attrs." + strings.Repeat("x", 600) + "#", 2, "1", 2 + 2, 0},
	} {
		d := NewDecoder()
		d.IgnoreUnknownKeys(true)
		keys := keysOfRows(tt.keys, upTo(tt.rows)...)
		values := slices.Repeat([]string{tt.value}, len(keys))
		var got roomForm
		allocs, bytes := leastAllocated(func() {
			if !strings.Contains(tt.keys, "attrs.") && !strings.Contains(tt.keys, "labels.") && !strings.Contains(tt.keys, "lists.") {
				got = roomForm{}
			}
			if err := d.DecodeValues(&got, keys, values); err != nil {
				t.Fatal(err)
			}
		})
		if allocs != tt.allocs || tt.bytes > 0 && strconv.IntSize == 64 && bytes > tt.bytes {
			t.Errorf("%d times %.60s: %d allocations of %d bytes, want %d of %d", tt.rows, tt.keys, allocs, bytes, tt.allocs, tt.bytes)
		}
		// No array in the pool holds a value, whose text it would keep.
		if buf, _ := valuesPool.Get().(*[maxPooledValues]string); *buf != [maxPooledValues]string{} {
			t.Errorf("%d times %.60s: values %q are left in the pool", tt.rows, tt.keys, *buf)
		}
	}

	// A map is made with room for all of its entries.
	const n = 40
	for name, fill := range map[string]func(dst *roomForm){
		"attrs":  func(dst *roomForm) { dst.Attrs = mapOf(n, 1) },
		"labels": func(dst *roomForm) { dst.Labels = mapOf(n, "1") },
		"lists":  func(dst *roomForm) { dst.Lists = mapOf(n, []string{"1"}) },
	} {
		d, keys, values := NewDecoder(), keysOfRows(name+".#", upTo(n)...), slices.Repeat([]string{"1"}, n)
		var got, want roomForm
		made, _ := leastAllocated(func() { fill(&want) })
		allocs, _ := leastAllocated(func() {
			got = roomForm{}
			if err := d.DecodeValues(&got, keys, values); err != nil {
				t.Fatal(err)
			}
		})
		if name == "lists" {
			made += n - 1 // want has the same list for all
		}
		if allocs != made+1 || !reflect.DeepEqual(got, want) { // and the names
			t.Errorf("%d entries of %s: %d allocations, want %d; got %v, want %v", n, name, allocs, made+1, got, want)
		}
	}
}

// mapOf returns a map with n entries of value, that was made for as many.
func mapOf[T any](n int, value T) map[string]T {
	m := make(map[string]T, n)
	for i := range n {
		m[strconv.Itoa(i)] = value
	}
	return m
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
		{"rows.1.n=1&a=x", ""},
		{"rows.1.n=1&a=x&name=x", "name"},
		{"rows.2.n=1&a=x&name=x", "a"},
		{"a=x&rows.2.n=1&name=x", "rows.2.n"},
		{"a=x&rows.0.n=1&ints=Q&name=x", "name"},
		{"a=x&rows.0.n=1&rows.1.n=1&ints=1", "ints"},
		{"rows.0.n=1&ints=Q&reals=Q&rows.1.n=1", ""},
		{"rows.0.n=1&name=x&ints=Q&reals=Q&rows.1.n=1&name=x", "rows.1.n"},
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

// What entries of maps are decoded into is used again. It must not keep the keys and the values
// of a request until then, and what finds the rows of a list not more room than most need.
func TestPoolsKeepLittle(t *testing.T) {
	t.Parallel()

	form := reflect.TypeFor[mapsForm]()
	d := newForms(&metaStore{max: 100}, form, 0).d
	info := d.cache.get(form)
	for i := range form.NumField() {
		name := form.Field(i).Tag.Get("schema")
		if form.Field(i).Type.Kind() != reflect.Map {
			continue
		}
		for n := range 6 {
			keys, values := keysOfRows(name+".#", upTo(n)...), []string{"1", "2", "1", "x", "2001-02-03T04:05:06Z"}[5-n:]
			_ = d.DecodeValues(new(mapsForm), keys, values) //nolint:errcheck // some values are wrong
			if e, ok := info.get(name).entries.Get().(*mapEntry); !ok || !e.key.IsZero() || !e.val.IsZero() {
				t.Errorf("%q left %+v behind", keys, e)
			}
		}
	}

	plan := &elementPlan{checks: make([]requiredGroup, 1)}
	for _, tt := range []struct {
		rows, step int
		kept       bool
	}{
		{3, 1, true}, {maxPooledElements, 1, true}, {maxPooledElements + 1, 1, false}, {2, maxPooledElements - 1, true}, {2, maxPooledElements, false}, {indexedElements, -1, true}, {120, -1, true},
	} {
		e := newElementChecks()
		for i := range tt.rows {
			index := i * tt.step
			if tt.step < 0 {
				index = tt.rows - 1 - i
			}
			if i > 0 { // the first is not looked for by its index
				if place, err := e.row(index, new(growTracker)); place != i || err != nil {
					t.Fatalf("row %d is put at %d, want %d (%v)", index, place, i, err)
				}
			}
			if err := e.element(appendElementID(nil, []pathHop{{index: []int{0}}}, index), plan, new(growTracker)); int(e.last) != i || err != nil {
				t.Fatalf("row %d is found at %d, want %d (%v)", index, e.last, i, err)
			}
		}
		if e.mixed != (tt.step < 0) {
			t.Errorf("%d rows, each %d further on: in no order is %v", tt.rows, tt.step, e.mixed)
		}
		if kept := e.reset(); kept != tt.kept || kept && (len(e.elems)+len(e.ids)+len(e.plans)+len(e.rows) != 0 || e.mixed || e.list != nil || slices.Max(e.rows[:cap(e.rows)]) != 0) {
			t.Errorf("%d rows, each %d further on: kept %v, want %v and nothing in it: %+v", tt.rows, tt.step, kept, tt.kept, e)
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

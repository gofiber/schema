package schema

import (
	"reflect"
	"strconv"
	"testing"
	"time"
)

// binderDecoder returns a decoder set up as fiber's binder sets up the one of a
// source. Unknown keys are ignored, empty values zero their fields, the tag is
// the source's, and a cookie gets exact names.
func binderDecoder(tag string, exact bool) *Decoder {
	d := NewDecoder()
	d.IgnoreUnknownKeys(true)
	d.SetAliasTag(tag)
	d.ExactNames(exact)
	d.ZeroEmpty(true)
	return d
}

type benchLevel string

type benchLine struct {
	SKU string `query:"sku,required"`
	Qty int    `query:"qty"`
}

// BenchmarkBinderShapes decodes the pairs fiber's binders hand DecodeValues, in
// the shapes requests bring them. Each decode gets a destination as fresh as a
// handler's.
func BenchmarkBinderShapes(b *testing.B) {
	// A request's headers: a few of them name fields of the destination.
	b.Run("header", func(b *testing.B) {
		type target struct {
			UserAgent string   `header:"User-Agent"`
			RequestID string   `header:"X-Request-Id"`
			Tags      []string `header:"X-Tags"`
		}
		keys := []string{
			"Host", "User-Agent", "Accept", "Accept-Encoding", "Accept-Language", "Connection",
			"Cache-Control", "Cookie", "Referer", "X-Request-Id", "X-Forwarded-For",
			"X-Forwarded-Proto", "X-Real-Ip", "Sec-Fetch-Mode", "Sec-Fetch-Site", "X-Tags", "X-Tags",
		}
		values := []string{
			"example.com", "Mozilla/5.0", "*/*", "gzip, br", "en-US", "keep-alive",
			"no-cache", "a=b", "https://example.com/", "0f8fad5b-d9cb-469f-a165-70867728950e", "10.0.0.1",
			"https", "10.0.0.2", "navigate", "same-origin", "alpha", "beta",
		}
		benchDecodeValues(b, binderDecoder("header", false), keys, values, func() any { return &target{} })
	})
	// Route parameters, each naming a field.
	b.Run("uri", func(b *testing.B) {
		type target struct {
			Org    string `uri:"org"`
			Repo   string `uri:"repo"`
			Branch string `uri:"branch"`
			Path   string `uri:"path"`
		}
		keys := []string{"org", "repo", "branch", "path"}
		values := []string{"gofiber", "schema", "main", "decoder.go"}
		benchDecodeValues(b, binderDecoder("uri", false), keys, values, func() any { return &target{} })
	})
	// Cookies, named exactly.
	b.Run("cookie", func(b *testing.B) {
		type target struct {
			Session string `cookie:"session_id"`
			Theme   string `cookie:"theme"`
			Visits  int    `cookie:"visits"`
		}
		keys := []string{"_ga", "_gid", "session_id", "theme", "visits", "csrf_token", "consent"}
		values := []string{"GA1.2.3", "GA1.2.4", "abc123", "dark", "42", "tok", "yes"}
		benchDecodeValues(b, binderDecoder("cookie", true), keys, values, func() any { return &target{} })
	})
	// A query of more pairs than DecodeValues indexes on its stack.
	b.Run("query40", func(b *testing.B) {
		type target struct {
			Q    string   `query:"q"`
			Sort string   `query:"sort"`
			Tag  []string `query:"tag"`
			Page int      `query:"page"`
			Size int      `query:"size"`
		}
		keys := []string{"q", "sort", "page", "size", "utm_source", "utm_medium"}
		values := []string{"shoes", "price", "2", "50", "news", "email"}
		for i := range 34 {
			keys, values = append(keys, "tag"), append(values, "t"+strconv.Itoa(i))
		}
		benchDecodeValues(b, binderDecoder("query", false), keys, values, func() any { return &target{} })
	})
	// Slice elements whose struct has a required field.
	b.Run("elements", func(b *testing.B) {
		type target struct {
			ID    string      `query:"id,required"`
			Lines []benchLine `query:"lines"`
		}
		keys := []string{"id", "lines.0.sku", "lines.0.qty", "lines.1.sku", "lines.1.qty"}
		values := []string{"o1", "A1", "2", "B2", "1"}
		benchDecodeValues(b, binderDecoder("query", false), keys, values, func() any { return &target{} })
	})
	// A form with a table of many rows.
	b.Run("rows", func(b *testing.B) {
		type row struct {
			SKU   string  `form:"sku"`
			Qty   int     `form:"qty"`
			Price float64 `form:"price"`
		}
		type target struct {
			ID   string `form:"id"`
			Rows []row  `form:"rows"`
		}
		keys, values := []string{"id"}, []string{"o1"}
		for i := range 20 {
			at := "rows." + strconv.Itoa(i)
			keys = append(keys, at+".sku", at+".qty", at+".price")
			values = append(values, "A"+strconv.Itoa(i), strconv.Itoa(i), "9.95")
		}
		benchDecodeValues(b, binderDecoder("form", false), keys, values, func() any { return &target{} })
	})
	// A table whose rows have required fields, and a column that the struct leaves out.
	b.Run("checked", func(b *testing.B) {
		type row struct {
			SKU  string `form:"sku,required"`
			Qty  int    `form:"qty,required"`
			Note string `form:"note"`
		}
		type target struct {
			ID   string `form:"id,required"`
			Rows []row  `form:"rows"`
		}
		keys, values := []string{"id"}, []string{"o1"}
		for i := range 20 {
			at := "rows." + strconv.Itoa(i)
			keys = append(keys, at+".selected", at+".sku", at+".qty", at+".note")
			values = append(values, "on", "A"+strconv.Itoa(i), strconv.Itoa(i), "none")
		}
		benchDecodeValues(b, binderDecoder("form", false), keys, values, func() any { return &target{} })
	})
	// Rows with a map each, whose keys the client makes up.
	b.Run("attributes", func(b *testing.B) {
		type row struct {
			SKU   string            `form:"sku"`
			Attrs map[string]string `form:"attrs"`
		}
		type target struct {
			ID   string `form:"id"`
			Rows []row  `form:"rows"`
		}
		keys, values := []string{"id"}, []string{"o1"}
		for i := range 5 {
			at := "rows." + strconv.Itoa(i)
			keys = append(keys, at+".sku", at+".attrs.color", at+".attrs.size", at+".attrs.weight")
			values = append(values, "A"+strconv.Itoa(i), "red", "XL", "1.5")
		}
		benchDecodeValues(b, binderDecoder("form", false), keys, values, func() any { return &target{} })
	})
	// A form of optional fields, half of them left empty.
	b.Run("optional", func(b *testing.B) {
		type target struct {
			Name    string   `form:"name"`
			Email   *string  `form:"email"`
			Phone   *string  `form:"phone"`
			Company string   `form:"company"`
			Age     *int     `form:"age"`
			Limit   int      `form:"limit"`
			News    bool     `form:"news"`
			Topics  []*int64 `form:"topics"`
		}
		keys := []string{"name", "email", "phone", "company", "age", "limit", "news", "topics", "topics", "topics"}
		values := []string{"Ann", "ann@example.com", "", "", "", "", "true", "3", "5", "8"}
		benchDecodeValues(b, binderDecoder("form", false), keys, values, func() any { return &target{} })
	})
	// A table sent row by row as two lists, so that each key comes again and again.
	b.Run("columns", func(b *testing.B) {
		type target struct {
			ID    string   `form:"id"`
			Items []string `form:"item"`
			Qtys  []int    `form:"qty"`
		}
		keys, values := []string{"id"}, []string{"o1"}
		for i := range 20 {
			keys = append(keys, "item", "qty")
			values = append(values, "A"+strconv.Itoa(i), strconv.Itoa(i))
		}
		benchDecodeValues(b, binderDecoder("form", false), keys, values, func() any { return &target{} })
	})
	// A form with optional parts, which are pointers.
	b.Run("parts", func(b *testing.B) {
		type address struct {
			Street string `form:"street"`
			City   string `form:"city"`
			Zip    string `form:"zip"`
		}
		type target struct {
			Name     string   `form:"name"`
			Billing  *address `form:"billing"`
			Shipping *address `form:"shipping"`
			Note     string   `form:"note"`
		}
		keys := []string{
			"name", "billing.street", "billing.city", "billing.zip", "shipping.street", "shipping.city", "shipping.zip", "note",
		}
		values := []string{"Ann", "1 Main St", "Springfield", "12345", "2 Side St", "Shelbyville", "54321", "ring twice"}
		benchDecodeValues(b, binderDecoder("form", false), keys, values, func() any { return &target{} })
	})
	// A filter by IDs and times, which unmarshal themselves.
	b.Run("texts", func(b *testing.B) {
		type target struct {
			ID    hexID     `query:"id"`
			Owner *hexID    `query:"owner"`
			From  time.Time `query:"from"`
			To    time.Time `query:"to"`
			Limit int       `query:"limit"`
			Tags  []hexID   `query:"tags"`
		}
		const id = "0f8fad5bd9cb469fa16570867728950e"
		keys := []string{"id", "owner", "from", "to", "limit", "tags", "tags"}
		values := []string{id, id, "2026-01-02T03:04:05Z", "2026-02-03T04:05:06Z", "50", id, id}
		benchDecodeValues(b, binderDecoder("query", false), keys, values, func() any { return &target{} })
	})
	// Defaults, a slice among them, for a query that names no field.
	b.Run("defaults", func(b *testing.B) {
		type target struct {
			Name  string   `query:"name,default:tom"`
			Hobby []string `query:"hobby,default:football|basketball"`
			ID    int      `query:"id,default:1"`
		}
		benchDecodeValues(b, binderDecoder("query", false), nil, nil, func() any { return &target{} })
	})
	// Slices of sized and named builtin kinds.
	b.Run("sizedSlices", func(b *testing.B) {
		type target struct {
			Ports  []int32      `query:"ports"`
			Levels []benchLevel `query:"levels"`
			Ratios []float32    `query:"ratios"`
		}
		keys := []string{"ports", "ports", "levels", "ratios"}
		values := []string{"80", "443", "debug,info", "0.5"}
		benchDecodeValues(b, binderDecoder("query", false), keys, values, func() any { return &target{} })
	})
}

// BenchmarkMapOfRows decodes the rows of a list from a map, which gives their keys in
// another order each time.
func BenchmarkMapOfRows(b *testing.B) {
	type plain struct {
		Name  string  `schema:"name"`
		Qty   int     `schema:"qty"`
		Price float64 `schema:"price"`
	}
	type checked struct {
		Name  string  `schema:"name,required"`
		Qty   int     `schema:"qty,required"`
		Price float64 `schema:"price"`
	}
	for _, rows := range []int{4, 40} {
		src := map[string][]string{}
		for i := range rows {
			at := "rows." + strconv.Itoa(i)
			src[at+".name"], src[at+".qty"], src[at+".price"] = []string{"chair"}, []string{"3"}, []string{"9.95"}
		}
		b.Run("plain"+strconv.Itoa(rows), func(b *testing.B) { benchDecodeRows[plain](b, src) })
		b.Run("checked"+strconv.Itoa(rows), func(b *testing.B) { benchDecodeRows[checked](b, src) })
	}
}

// benchDecodeRows decodes src into a new struct with a list of rows.
func benchDecodeRows[row any](b *testing.B, src map[string][]string) {
	b.Helper()
	type form struct {
		Rows []row `schema:"rows"`
	}
	d := NewDecoder()
	b.ReportAllocs()
	for b.Loop() {
		if err := d.Decode(new(form), src); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkNewDecoder sets up a decoder and decodes one query with it, as fiber
// does when its pool holds none. Another decoder has seen the struct before.
func BenchmarkNewDecoder(b *testing.B) {
	type target struct {
		ID    string      `query:"id,required"`
		Sort  string      `query:"sort,default:price"`
		Page  int         `query:"page,default:1"`
		Lines []benchLine `query:"lines"`
	}
	keys, values := []string{"id", "page", "lines.0.sku", "lines.0.qty"}, []string{"o1", "2", "A1", "3"}
	if err := binderDecoder("query", false).DecodeValues(&target{}, keys, values); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := binderDecoder("query", false).DecodeValues(&target{}, keys, values); err != nil {
			b.Fatal(err)
		}
	}
}

// benchDecodeValues decodes keys and values with d into the struct fresh points
// to, zeroed before each decode.
func benchDecodeValues(b *testing.B, d *Decoder, keys, values []string, fresh func() any) {
	b.Helper()
	dst := fresh()
	if err := d.DecodeValues(dst, keys, values); err != nil {
		b.Fatal(err)
	}
	v := reflect.ValueOf(dst).Elem()
	b.ReportAllocs()
	for b.Loop() {
		v.SetZero()
		if err := d.DecodeValues(dst, keys, values); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkManyTypesDecode decodes into a number of types in turn.
func BenchmarkManyTypesDecode(b *testing.B) {
	for _, n := range []int{1, 8, 32, 128} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			d, types := NewDecoder(), slotTypes(n)
			forms, keys, values := make([]any, n), make([][]string, n), []string{"shoes"}
			for i, typ := range types {
				forms[i], keys[i] = reflect.New(typ).Interface(), []string{typ.Field(0).Name}
			}
			for i := 0; b.Loop(); i = (i + 7) % n {
				if err := d.DecodeValues(forms[i], keys[i], values); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

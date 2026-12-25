package schema

import (
	"reflect"
	"strconv"
	"unsafe"

	utils "github.com/gofiber/utils/v2"
)

// maxNumbersText bounds the text of the numbers that share its allocation. A
// value that the caller keeps can keep that of its neighbors reachable, which is
// then no more than two values of maxScratchValueLen take.
const maxNumbersText = 2 * maxScratchValueLen

// maxNumberText is the length of the longest text that numberTexts puts there: a
// sign, 13 digits, a point and encFloatPrec digits.
const maxNumberText = 21

// numberTexts sets strings to the texts of numbers. Those it has to format share
// an allocation. Their strings get the text when that is made, by finish at last.
type numberTexts struct {
	buf  [maxNumbersText]byte
	at   [16]*string // the strings that wait for their text
	ends [16]uint8   // and where it ends in buf
	n    int
	end  int
}

// set sets *at to the text of the scalar of the builtin kind k at p, which is not
// a string.
func (t *numberTexts) set(at *string, p unsafe.Pointer, k reflect.Kind) {
	var text []byte
	switch k {
	case reflect.Bool:
		*at = strconv.FormatBool(*(*bool)(p))
		return
	case reflect.Int8:
		*at = utils.FormatInt8(*(*int8)(p))
		return
	case reflect.Uint8:
		*at = utils.FormatUint8(*(*uint8)(p))
		return
	case reflect.Int, reflect.Int16, reflect.Int32, reflect.Int64:
		n := signedAt(p, k)
		if n > -100 && n < 1000 {
			*at = utils.FormatInt(n) // which has these in a table
			return
		}
		text = utils.AppendInt(t.buf[:t.end], n)
	case reflect.Uint, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n := unsignedAt(p, k)
		if n < 1000 {
			*at = utils.FormatUint(n) // which has these in a table
			return
		}
		text = utils.AppendUint(t.buf[:t.end], n)
	default:
		f, bitSize := 0.0, 64
		if k == reflect.Float32 {
			f, bitSize = float64(*(*float32)(p)), 32
		} else {
			f = *(*float64)(p)
		}
		var ok bool
		if text, ok = appendFloatFixed(t.buf[:t.end], f, bitSize); !ok {
			*at = formatFloatFixed(f, bitSize)
			return
		}
	}
	t.end = len(text)
	t.at[t.n], t.ends[t.n] = at, uint8(t.end) //nolint:gosec // G115 - at most maxNumbersText
	if t.n++; t.n == len(t.at) || t.end > len(t.buf)-maxNumberText {
		t.share()
	}
}

// of returns the texts of the n scalars of the builtin kind k that lie from p on. Some
// can wait for finish.
func (t *numberTexts) of(p unsafe.Pointer, n int, k reflect.Kind) []string {
	values := make([]string, n)
	if k == reflect.String {
		copy(values, unsafe.Slice((*string)(p), n))
		return values
	}
	size := builtinKindSize[k]
	for i := range values {
		t.set(&values[i], unsafe.Add(p, uintptr(i)*size), k)
	}
	return values
}

// ofPointers is of for n pointers to such scalars.
func (t *numberTexts) ofPointers(p unsafe.Pointer, n int, k reflect.Kind) []string {
	values := make([]string, n)
	for i, at := range unsafe.Slice((*unsafe.Pointer)(p), n) {
		switch {
		case at == nil:
			values[i] = "null"
		case k == reflect.String:
			values[i] = *(*string)(at)
		default:
			t.set(&values[i], at, k)
		}
	}
	return values
}

// finish gives the strings that wait their text. Until then nothing may copy them.
func (t *numberTexts) finish() {
	if t.n > 0 {
		t.share()
	}
}

// share makes the allocation for finish.
//
//go:noinline // or finish would bring all of it into the loops that call it
func (t *numberTexts) share() {
	text, from := string(t.buf[:t.end]), uint8(0)
	for i, at := range t.at[:t.n] {
		*at = text[from:t.ends[i]]
		from = t.ends[i]
	}
	t.n, t.end = 0, 0
}

// numberText returns the text of the scalar of the builtin kind k at p, which is not a
// string.
func numberText(p unsafe.Pointer, k reflect.Kind) string {
	switch k {
	case reflect.Bool:
		return strconv.FormatBool(*(*bool)(p))
	case reflect.Int8:
		return utils.FormatInt8(*(*int8)(p))
	case reflect.Uint8:
		return utils.FormatUint8(*(*uint8)(p))
	case reflect.Int, reflect.Int16, reflect.Int32, reflect.Int64:
		return utils.FormatInt(signedAt(p, k))
	case reflect.Uint, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return utils.FormatUint(unsignedAt(p, k))
	case reflect.Float32:
		return formatFloatFixed(float64(*(*float32)(p)), 32)
	}
	return formatFloatFixed(*(*float64)(p), 64)
}

// signedAt returns the signed integer of the kind k at p.
func signedAt(p unsafe.Pointer, k reflect.Kind) int64 {
	switch k {
	case reflect.Int16:
		return int64(*(*int16)(p))
	case reflect.Int32:
		return int64(*(*int32)(p))
	case reflect.Int64:
		return *(*int64)(p)
	}
	return int64(*(*int)(p))
}

// unsignedAt returns the unsigned integer of the kind k at p.
func unsignedAt(p unsafe.Pointer, k reflect.Kind) uint64 {
	switch k {
	case reflect.Uint16:
		return uint64(*(*uint16)(p))
	case reflect.Uint32:
		return uint64(*(*uint32)(p))
	case reflect.Uint64:
		return *(*uint64)(p)
	}
	return uint64(*(*uint)(p))
}

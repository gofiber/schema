package schema

import (
	"math"
	"math/rand/v2"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fillRandom sets v at random, or leaves it zero. So it does what v holds, as many pointers
// and lists deep as depth says. If structs is not nil, some of the pointers lead to one of those,
// which are all that there are so far. A pointer to a channel stays nil.
func fillRandom(r *rand.Rand, v reflect.Value, depth int, structs map[reflect.Type][]reflect.Value) {
	v = reflect.NewAt(v.Type(), v.Addr().UnsafePointer()).Elem() // also what is unexported
	if v.Kind() == reflect.Struct {
		if structs != nil {
			structs[v.Type()] = append(structs[v.Type()], v)
		}
		for i := range v.NumField() {
			fillRandom(r, v.Field(i), depth, structs)
		}
		return
	}
	if r.IntN(3) == 0 || v.Kind() == reflect.Pointer && v.Type().Elem().Kind() == reflect.Chan {
		return
	}
	switch shift := r.IntN(64); {
	case v.Kind() == reflect.Pointer:
		if known := structs[v.Type().Elem()]; len(known) > 0 && r.IntN(3) == 0 {
			v.Set(known[r.IntN(len(known))].Addr())
		} else if depth > 0 {
			v.Set(reflect.New(v.Type().Elem()))
			fillRandom(r, v.Elem(), depth-1, structs)
		}
	case v.Kind() == reflect.Slice:
		if depth > 0 {
			// Not from the start of an array, so that small elements lie at any address.
			from := r.IntN(8)
			v.Set(reflect.MakeSlice(v.Type(), 16, 16).Slice(from, from+r.IntN(6)))
			for i := range v.Len() {
				fillRandom(r, v.Index(i), depth-1, structs)
			}
		}
	case v.Kind() == reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		for i := range 2 {
			v.SetMapIndex(reflect.ValueOf(strconv.Itoa(i)).Convert(v.Type().Key()), reflect.Zero(v.Type().Elem()))
		}
	case v.Kind() == reflect.String:
		v.SetString(strings.Repeat("ab ", r.IntN(30)))
	case v.Kind() == reflect.Bool:
		v.SetBool(true)
	case v.CanFloat():
		floats := []float64{math.Copysign(0, -1), math.Inf(1), math.Inf(-1), 1e300, 1e-7, -1e15, 0.1, 1 << 53, r.NormFloat64(), 1000 * r.NormFloat64()}
		v.SetFloat(floats[r.IntN(len(floats))])
	case v.CanInt():
		v.SetInt(int64(r.Uint64()) >> shift) //nolint:gosec // G115 - any will do
	case v.CanUint():
		v.SetUint(r.Uint64() >> shift)
	}
}

// leastAllocated returns how many allocations f makes, and of how many bytes, when it finds
// what it left in the pools the last time.
func leastAllocated(f func()) (times, bytes uint64) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	times, bytes = math.MaxUint64, math.MaxUint64
	var before, after runtime.MemStats
	for range 100 { // under the race detector a pool drops every fourth value
		runtime.ReadMemStats(&before)
		f()
		runtime.ReadMemStats(&after)
		times, bytes = min(times, after.Mallocs-before.Mallocs), min(bytes, after.TotalAlloc-before.TotalAlloc)
	}
	return times, bytes
}

// whileItWaits runs change when call has found out all and waits for the lock l to store it.
func whileItWaits(t *testing.T, l *sync.RWMutex, call, change func()) {
	t.Helper()

	l.RLock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		call()
	}()
	for l.TryRLock() { // it fails once a writer waits
		l.RUnlock()
		select {
		case <-done:
			t.Fatal("the call stored what it found without the lock")
		default:
			runtime.Gosched()
		}
	}
	change()
	l.RUnlock()
	<-done
}

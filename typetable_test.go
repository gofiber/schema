package schema

import (
	"math/rand/v2"
	"sync"
	"testing"
)

// Whatever the addresses and their number, each type is found with what was added for it
// first, no other type is, nor a free slot for a nil interface, whose address is 0, and at
// least half of the slots stay free. Lookups can run meanwhile.
func TestTypeTable(t *testing.T) {
	t.Parallel()

	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404 - the same addresses each time
	for _, stride := range []uintptr{8, 56, 64, 96, 4096, 0} {
		addrs := make([]uintptr, 500)
		for i := range addrs {
			if addrs[i] = 0x1000_0000 + uintptr(i)*stride; stride == 0 {
				addrs[i] = uintptr(r.Uint32()) &^ 7
			}
		}
		var table typeTable[uintptr]
		var wg sync.WaitGroup
		done := make(chan struct{})
		wg.Go(func() {
			for i := 0; ; i++ {
				select {
				case <-done:
					return
				default:
				}
				if addr := addrs[i%len(addrs)]; table.find(addr) != nil && *table.find(addr) != addr {
					t.Errorf("stride %d: found what is known of another type for %#x", stride, addr)
				}
			}
		})
		known := map[uintptr]bool{}
		for _, addr := range addrs {
			if got := table.find(addr); (got != nil) != known[addr] {
				t.Errorf("stride %d: found %#x to be %v before it was added", stride, addr, got)
			}
			known[addr] = true
			table.add(addr, addr)
			table.add(addr, 1) // comes too late
			slots := table.slots.Load()
			if n := len(slots.entries); slots.taken != len(known) || 2*len(known) > n || n > minTypeSlots && 4*len(known) < n {
				t.Fatalf("stride %d: %d types take %d slots of %d", stride, len(known), slots.taken, n)
			}
		}
		close(done)
		wg.Wait()
		for _, addr := range addrs {
			if got := table.find(addr); got == nil || *got != addr {
				t.Errorf("stride %d: found %v for %#x", stride, got, addr)
			}
		}
		if table.find(0) != nil {
			t.Errorf("stride %d: found a free slot for the address 0", stride)
		}
		if table.clear(); table.find(addrs[0]) != nil {
			t.Errorf("stride %d: found a type in the empty table", stride)
		}
	}
}

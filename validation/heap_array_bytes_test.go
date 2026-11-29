package validation

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

// heapArrayBytes is at least what the runtime allocates for an array of n
// bytes and, for storage whose release must not exceed what it frees, not
// much more: within an eighth plus 16 bytes of a small allocation, never
// above the largest size class for a small one, and the exact pages of a
// large one.
func TestHeapArrayBytesCoversTheAllocation(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector changes allocations")
	}
	var sink [][]byte
	allocated := func(n int64) int64 {
		best := int64(-1)
		for attempt := 0; attempt < 5; attempt++ {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			sink = append(sink[:0], make([]byte, n))
			runtime.ReadMemStats(&after)
			if d := int64(after.TotalAlloc - before.TotalAlloc); best < 0 || d < best {
				best = d
			}
		}
		return best
	}
	for _, n := range []int64{1, 15, 100, 1000, 3000, 20000, 30000, 32768, 32769, 40000, 100000, 1 << 20, 3<<20 + 5} {
		got, heap := heapArrayBytes(n), allocated(n)
		if got < heap {
			t.Errorf("%d bytes: charged %d, the runtime allocates %d", n, got, heap)
		}
		if n <= 32<<10 && (got > heap+n/8+16 || got > 32<<10) {
			t.Errorf("%d bytes: charged %d for a %d-byte allocation", n, got, heap)
		}
		if n > 32<<10 && got != heap {
			t.Errorf("%d bytes: charged %d, a large allocation takes %d", n, got, heap)
		}
	}
	runtime.KeepAlive(sink)
	if heapArrayBytes(0) != 0 || heapArrayBytes(-1) != 0 {
		t.Fatal("an empty array is charged")
	}
}

// The pack's node order is scratch: charged before the first record is put,
// released after the last, and a pack it does not fit refuses before
// putting any.
func TestTimelineCompactPackOrderIsCharged(t *testing.T) {
	records := make(map[NodeID]int, 1000)
	for id := NodeID(1); id <= 1000; id++ {
		records[id] = int(id)
	}
	charge := allocationSlack(1000 * 8)
	s := rationalSession(t, Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 30})
	var released int64
	puts := 0
	err := compactPack(context.Background(), s, records, &released, func(s *Session, id NodeID, v int) (int64, error) {
		if used := rationalUsage(t, s, BudgetBufferedBytes); used != charge {
			t.Fatalf("while the pack runs %d bytes are charged, want the order's %d", used, charge)
		}
		puts++
		return int64(v), nil
	})
	if err != nil || puts != 1000 || released != 1000*1001/2 {
		t.Fatalf("pack: err=%v puts=%d released=%d", err, puts, released)
	}
	if used := rationalUsage(t, s, BudgetBufferedBytes); used != 0 {
		t.Fatalf("the order keeps %d bytes charged after the pack", used)
	}
	tight := rationalSession(t, Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: charge - 1})
	err = compactPack(context.Background(), tight, records, &released, func(*Session, NodeID, int) (int64, error) {
		t.Fatal("a record was put although the order does not fit")
		return 0, nil
	})
	var resource *ResourceError
	if !errors.As(err, &resource) {
		t.Fatalf("a pack whose order does not fit returned %v", err)
	}
}

// A performance stash array of each element type is charged at least what
// the runtime allocates for it.
func TestPerformanceStashArraysChargeTheirAllocation(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector changes allocations")
	}
	for capacity := 8; capacity <= 1<<14; capacity *= 2 {
		for _, c := range []struct {
			name     string
			charged  int64
			allocate func()
		}{
			{"records", performanceArrayBytes[performanceWindowRecord](capacity), func() { recordSink = make([]performanceWindowRecord, 0, capacity) }},
			{"anchors", performanceArrayBytes[performanceWindowAnchor](capacity), func() { anchorSink = make([]performanceWindowAnchor, 0, capacity) }},
			{"ranges", performanceArrayBytes[[2]NodeID](capacity), func() { rangeSink = make([][2]NodeID, 0, capacity) }},
		} {
			if allocated := minimumAllocation(c.allocate); c.charged < allocated {
				t.Errorf("%d %s: charged %d, the runtime allocates %d", capacity, c.name, c.charged, allocated)
			}
		}
	}
}

// The sinks keep a measured array on the heap; typed, so that keeping it
// allocates nothing more.
var (
	recordSink []performanceWindowRecord
	anchorSink []performanceWindowAnchor
	rangeSink  [][2]NodeID
)

// minimumAllocation is the fewest bytes the runtime counts as allocated over
// five runs of allocate: other goroutines can only add to a run.
func minimumAllocation(allocate func()) int64 {
	best := int64(-1)
	for attempt := 0; attempt < 5; attempt++ {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		allocate()
		runtime.ReadMemStats(&after)
		if d := int64(after.TotalAlloc - before.TotalAlloc); best < 0 || d < best {
			best = d
		}
	}
	return best
}

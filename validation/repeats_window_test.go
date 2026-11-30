package validation

import (
	"context"
	"fmt"
	"testing"
	"unsafe"
)

// Adjacent windows make one range; a node is inside a range exactly when
// its identity lies in it; growing the list charges the new array and
// releases the old one.
func TestWindowRepeatsRanges(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	s.sequence = []NodeID{1, 2, 3, 4, 5, 10, 11, 12, 20, 21}
	var x windowNodeRanges
	before := s.retained
	charged := int64(0)
	for _, w := range []evaluationWindow{{first: 0, end: 2}, {first: 2, end: 5}, {first: 6, end: 8}, {first: 9, end: 10}} {
		added, err := x.add(s, w)
		if err != nil {
			t.Fatal(err)
		}
		charged += added
	}
	if len(x.list) != 3 || x.list[0] != (windowNodeRange{1, 6}) || x.list[1] != (windowNodeRange{11, 13}) || x.list[2] != (windowNodeRange{21, 22}) {
		t.Fatalf("ranges %v", x.list)
	}
	if s.retained-before != charged || charged != int64(cap(x.list))*windowNodeRangeBytes {
		t.Fatalf("charged %d, reported %d, array of %d", s.retained-before, charged, cap(x.list))
	}
	for id, want := range map[NodeID]bool{0: false, 1: true, 5: true, 6: false, 10: false, 11: true, 12: true, 13: false, 20: false, 21: true, 22: false} {
		if got := x.contains(id); got != want {
			t.Errorf("contains(%d) = %v", id, got)
		}
	}
	// Nine ranges grow the array once more.
	for i := 0; i < 6; i++ {
		s.sequence = append(s.sequence, NodeID(100+10*i))
		if added, err := x.add(s, evaluationWindow{first: len(s.sequence) - 1, end: len(s.sequence)}); err != nil {
			t.Fatal(err)
		} else {
			charged += added
		}
	}
	if s.retained-before != charged || charged != int64(cap(x.list))*windowNodeRangeBytes {
		t.Fatalf("after growth: charged %d, reported %d, array of %d", s.retained-before, charged, cap(x.list))
	}
}

// The search holds only while identities follow document order.
func TestWindowRepeatsConfirmation(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	for _, c := range []struct {
		sequence []NodeID
		want     string
	}{
		{[]NodeID{1, 2, 7, 9}, ""},
		{[]NodeID{1, 2, 7, 3, 8}, "unordered"},
		{[]NodeID{1, 2, 2}, "unordered"},
		{nil, ""},
	} {
		s.sequence = c.sequence
		got, err := s.confirmWindowRepeats(context.Background())
		if err != nil || got != c.want {
			t.Fatalf("%v: %q, %v", c.sequence, got, err)
		}
	}
}

// The search ends once: a second drop releases and reports nothing, and an
// adopted search is not dropped.
func TestWindowRepeatsDropOnce(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	k := &windowRepeats{}
	s.repeats = k
	if err := s.retain(500); err != nil {
		t.Fatal(err)
	}
	k.retained = 500
	var reasons []string
	defer setWindowRepeatsObserver(setWindowRepeatsObserver(func(reason string, _ int) { reasons = append(reasons, reason) }))
	before := s.retained
	s.dropWindowRepeats("present")
	s.dropWindowRepeats("unsettled")
	if before-s.retained != 500 || len(reasons) != 1 || reasons[0] != "present" || k.failed != "present" {
		t.Fatalf("released %d, reported %v, failed %q", before-s.retained, reasons, k.failed)
	}
	adopted := &windowRepeats{}
	s.repeats = adopted
	s.windowRepeatsAdopted()
	s.dropWindowRepeats("unsettled")
	if len(reasons) != 2 || reasons[1] != "" || adopted.failed != "" {
		t.Fatalf("reported %v, failed %q", reasons, adopted.failed)
	}
}

// The search's state is charged when the profile's provider is indexed, at
// least its size, and the state holds exactly that charge; a profile
// without one repeats provider indexes nothing.
func TestWindowRepeatsStateIsCharged(t *testing.T) {
	key := RuleKey{"repeats", 1}
	for _, providers := range []int{0, 1, 2} {
		s := rationalSession(t, Budgets{})
		t.Cleanup(s.cleanup)
		s.profile.ID = "profile"
		catalog := &CompiledCatalog{rules: map[RuleKey]RuleDefinition{}, plans: map[string]Plan{}, phases: map[ProfileID][]catalogPhase{}}
		for i := 0; i < providers; i++ {
			k := RuleKey{"repeats", uint32(i + 1)}
			name := fmt.Sprintf("repeats-%d", i)
			catalog.rules[k] = RuleDefinition{Key: k, Predicate: name}
			catalog.plans[name] = Plan{kind: planContextRepeats, context: &contextPlan{Bindings: &contextBindings{}}}
			catalog.phases["profile"] = append(catalog.phases["profile"], catalogPhase{rule: k})
		}
		s.catalog = catalog
		before := s.retained
		if err := s.indexWindowRepeats(); err != nil {
			t.Fatal(err)
		}
		if providers != 1 {
			if s.repeats != nil || s.retained != before {
				t.Fatalf("%d providers: indexed %v, charged %d", providers, s.repeats != nil, s.retained-before)
			}
			continue
		}
		k := s.repeats
		if k == nil || k.key != key || k.reader == nil {
			t.Fatalf("state %+v", k)
		}
		size := int64(unsafe.Sizeof(windowRepeats{}) + unsafe.Sizeof(contextReader{}))
		if s.retained-before != windowRepeatsStateBytes || k.retained != windowRepeatsStateBytes || windowRepeatsStateBytes < size {
			t.Fatalf("charged %d, held %d, state of %d bytes", s.retained-before, k.retained, size)
		}
		// Indexing is once per session.
		if err := s.indexWindowRepeats(); err != nil || s.retained-before != windowRepeatsStateBytes {
			t.Fatalf("second index charged %d, %v", s.retained-before, err)
		}
		s.dropWindowRepeats("unsettled")
		if s.retained != before {
			t.Fatalf("%d bytes left after the drop", s.retained-before)
		}
	}
}

// Work a window dropped is not adopted: Finish reads the whole document.
func TestWindowRepeatsDroppedWorkIsNotAdopted(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	key := RuleKey{"repeats", 1}
	plan := &contextPlan{Bindings: &contextBindings{}}
	s.sequence = []NodeID{1, 2, 3}
	for _, c := range []struct {
		failed  string
		adopted bool
		want    bool
	}{{"", false, true}, {"present", false, false}, {"unbound", false, false}, {"", true, false}} {
		s.repeats = &windowRepeats{key: key, plan: plan, failed: c.failed, adopted: c.adopted}
		sealed, err := s.adoptWindowRepeats(context.Background(), key, plan)
		if err != nil || (sealed != nil) != c.want {
			t.Fatalf("failed %q, adopted %v: sealed %v, %v", c.failed, c.adopted, sealed != nil, err)
		}
		if other, _ := s.adoptWindowRepeats(context.Background(), RuleKey{"other", 1}, plan); other != nil {
			t.Fatalf("another provider adopted the work")
		}
	}
}

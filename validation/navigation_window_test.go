package validation

import (
	"context"
	"fmt"
	"testing"
	"unsafe"
)

// navigationWindowUnit is a session with nodes 1..n, node i the child of
// node parent[i], all of one window of nodes first..last.
func navigationWindowUnit(t *testing.T, parent map[NodeID]NodeID, first, last NodeID) (*Session, *windowNavigation) {
	t.Helper()
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	s.documentID = "navigation-unit"
	s.nodes = map[NodeID]*factNode{}
	for id := NodeID(1); id <= last+2; id++ {
		s.nodes[id] = &factNode{header: retainedHeader{ID: id, Parent: parent[id]}}
		s.sequence = append(s.sequence, id)
	}
	k := &windowNavigation{}
	if _, err := k.ranges.add(s, evaluationWindow{first: int(first - 1), end: int(last)}); err != nil {
		t.Fatal(err)
	}
	return s, k
}

// The walk from a window's node visits the node, its kept ancestors, then
// the nodes outside windows above them, as the walk through nodes does.
func TestWindowNavigationWalksTheChain(t *testing.T) {
	// 1 root, 2 part, 3 measure (window 3..6), 4 direction, 5 sound, 6 midi.
	parent := map[NodeID]NodeID{2: 1, 3: 2, 4: 3, 5: 4, 6: 5}
	s, k := navigationWindowUnit(t, parent, 3, 6)
	k.captures = []navigationCapture{{id: 5, chain: []NodeID{4, 3, 2}}, {id: 6, chain: []NodeID{5, 4, 3, 2}}}
	var visited []NodeID
	if err := k.walk(s, 6, func(id NodeID) (bool, error) { visited = append(visited, id); return false, nil }); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(visited) != "[6 5 4 3 2 1]" {
		t.Fatalf("visited %v", visited)
	}
	timeline := &timelineService{}
	timeline.Playback.Sounds = map[NodeID]soundPlaybackContext{5: {}}
	if owner, err := k.soundOwner(context.Background(), s, timeline, 6); err != nil || owner != 5 {
		t.Fatalf("owner %d, %v", owner, err)
	}
	// An owner above the window is found among the nodes outside it.
	timeline.Playback.Sounds = map[NodeID]soundPlaybackContext{1: {}}
	if owner, err := k.soundOwner(context.Background(), s, timeline, 6); err != nil || owner != 1 {
		t.Fatalf("owner above the window %d, %v", owner, err)
	}
	timeline.Playback.Sounds = nil
	if owner, err := k.soundOwner(context.Background(), s, timeline, 6); err != nil || owner != 0 {
		t.Fatalf("no owner %d, %v", owner, err)
	}
	// The origin is the first fact on the walk.
	part := NodeRef{s.documentID, 2}
	timeline.Facts = map[NodeID]timelineEventFact{3: {Part: Evidence[NodeRef]{State: EvidenceKnown, Value: part}}}
	if fact, err := k.origin(context.Background(), s, timeline, 5); err != nil || fact.Part.Value != part {
		t.Fatalf("origin %+v, %v", fact, err)
	}
	timeline.Facts = nil
	if fact, err := k.origin(context.Background(), s, timeline, 5); err != nil || fact.Part.State == EvidenceKnown {
		t.Fatalf("no origin %+v, %v", fact, err)
	}
	if s.navigationContract != nil {
		t.Fatal(s.navigationContract)
	}
	// A window's node without its ancestors is a defect, not a guess.
	if _, err := k.soundOwner(context.Background(), s, timeline, 4); err != nil || s.navigationContract == nil {
		t.Fatalf("a walk without ancestors: %v, %v", err, s.navigationContract)
	}
}

// While the provider reads with what windows kept, a read of a window's
// node through Session.node is a defect; a node outside windows is read as
// before, and the seal ends with the work.
func TestWindowNavigationSealsNodeReads(t *testing.T) {
	s, k := navigationWindowUnit(t, map[NodeID]NodeID{}, 3, 6)
	s.navigation, s.navigationSealed = k, true
	if s.node(2) == nil || s.node(7) == nil || s.navigationContract != nil {
		t.Fatalf("a node outside windows: %v", s.navigationContract)
	}
	s.endNodeSeal(&windowNavigation{})
	if s.node(4); s.navigationContract == nil {
		t.Fatal("a window's node read in Finish")
	}
	s.navigationContract = nil
	s.releaseWindowNavigation(k)
	if s.navigationSealed || s.node(4) == nil || s.navigationContract != nil {
		t.Fatalf("seal after the work ended: %v, %v", s.navigationSealed, s.navigationContract)
	}
}

// Note bits cover every node of the last range as windows merge into it;
// growth charges the new array, releases the old, and what the state holds
// equals what the session was charged.
func TestWindowNavigationNoteBits(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	for id := NodeID(1); id <= 400; id++ {
		s.sequence = append(s.sequence, id)
	}
	k := &windowNavigation{}
	before := s.retained
	for _, w := range []evaluationWindow{{first: 0, end: 10}, {first: 10, end: 200}, {first: 201, end: 400}} {
		added, err := k.ranges.add(s, w)
		if err != nil {
			t.Fatal(err)
		}
		k.retained += added
		if err := k.growNotes(s, w); err != nil {
			t.Fatal(err)
		}
		for _, id := range s.sequence[w.first:w.end] {
			if id%7 == 0 {
				k.markNote(id)
			}
		}
	}
	if len(k.ranges.list) != 2 || len(k.notes) != 2 {
		t.Fatalf("ranges %v, bit arrays %d", k.ranges.list, len(k.notes))
	}
	for id := NodeID(1); id <= 400; id++ {
		// Node 201 is in no window.
		want := id%7 == 0 && id != 201
		if got := k.noteSearched(id); got != want {
			t.Fatalf("noteSearched(%d) = %v", id, got)
		}
	}
	held := int64(cap(k.ranges.list))*windowNodeRangeBytes + int64(cap(k.notes))*navigationBitsBytes
	for _, bits := range k.notes {
		held += int64(cap(bits)) * 8
	}
	if s.retained-before != k.retained || k.retained != held {
		t.Fatalf("charged %d, held %d, arrays of %d bytes", s.retained-before, k.retained, held)
	}
}

// A capture is found by its node, and its charge covers its parts.
func TestWindowNavigationCaptures(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	k := &windowNavigation{}
	before := s.retained
	for id := NodeID(2); id <= 40; id += 2 {
		c := navigationCapture{id: id, chain: []NodeID{1}, barline: &navigationBarlineFacts{repeat: true, direction: Evidence[string]{State: EvidenceKnown, Value: "backward"}}}
		if id%4 == 0 {
			c.listening = &navigationListeningCapture{statements: []NavigationListeningStatement{{Player: Evidence[string]{State: EvidenceKnown, Value: "a long player name"}}}}
		}
		if err := k.keep(context.Background(), s, c); err != nil {
			t.Fatal(err)
		}
	}
	for id := NodeID(1); id <= 41; id++ {
		c := k.capture(id)
		if (c != nil) != (id%2 == 0) || c != nil && c.id != id {
			t.Fatalf("capture(%d) = %+v", id, c)
		}
	}
	if s.retained-before != k.retained {
		t.Fatalf("charged %d, held %d", s.retained-before, k.retained)
	}
	minimum := int64(cap(k.captures)) * navigationCaptureBytes
	for _, c := range k.captures {
		minimum += int64(unsafe.Sizeof(navigationBarlineFacts{})) + int64(cap(c.chain))*8
		if c.listening != nil {
			minimum += int64(unsafe.Sizeof(navigationListeningCapture{})) + int64(unsafe.Sizeof(NavigationListeningStatement{})) + int64(len("a long player name"))
		}
	}
	if k.retained < minimum {
		t.Fatalf("charged %d for at least %d bytes", k.retained, minimum)
	}
}

// Finish adopts what windows kept only while identities follow document
// order and every playback note of a window was read there.
func TestWindowNavigationConfirmation(t *testing.T) {
	s, k := navigationWindowUnit(t, map[NodeID]NodeID{}, 2, 6)
	if err := k.growNotes(s, evaluationWindow{first: 1, end: 6}); err != nil {
		t.Fatal(err)
	}
	k.markNote(3)
	timeline := &timelineService{}
	timeline.Playback.Notes = map[NodeID]notePlaybackContext{3: {}, 8: {}}
	if got, err := s.confirmWindowNavigation(context.Background(), k, timeline); err != nil || got != "" {
		t.Fatalf("everything held: %q, %v", got, err)
	}
	timeline.Playback.Notes[4] = notePlaybackContext{}
	if got, _ := s.confirmWindowNavigation(context.Background(), k, timeline); got != "note" {
		t.Fatalf("a playback note no window read: %q", got)
	}
	delete(timeline.Playback.Notes, 4)
	s.sequence[2], s.sequence[3] = s.sequence[3], s.sequence[2]
	if got, _ := s.confirmWindowNavigation(context.Background(), k, timeline); got != "unordered" {
		t.Fatalf("identities out of order: %q", got)
	}
}

// The work ends once; adopted work is not dropped; dropped work is not
// adopted.
func TestWindowNavigationEndsOnce(t *testing.T) {
	s := rationalSession(t, Budgets{})
	t.Cleanup(s.cleanup)
	key, plan := RuleKey{"navigation", 1}, &contextPlan{Bindings: &contextBindings{}}
	k := &windowNavigation{key: key, plan: plan}
	s.navigation = k
	if err := s.retain(500); err != nil {
		t.Fatal(err)
	}
	k.retained = 500
	var reasons []string
	defer setWindowNavigationObserver(setWindowNavigationObserver(func(reason string, _ int) { reasons = append(reasons, reason) }))
	before := s.retained
	s.dropWindowNavigation("unbound")
	s.dropWindowNavigation("unsettled")
	if before-s.retained != 500 || len(reasons) != 1 || reasons[0] != "unbound" {
		t.Fatalf("released %d, reported %v", before-s.retained, reasons)
	}
	if got, err := s.adoptWindowNavigation(context.Background(), key, plan, &timelineService{}); got != nil || err != nil {
		t.Fatalf("dropped work adopted: %v, %v", got != nil, err)
	}
	adopted := &windowNavigation{key: key, plan: plan}
	s.navigation = adopted
	if got, _ := s.adoptWindowNavigation(context.Background(), RuleKey{"other", 1}, plan, &timelineService{}); got != nil {
		t.Fatal("another provider adopted the work")
	}
	if got, err := s.adoptWindowNavigation(context.Background(), key, plan, &timelineService{}); got != adopted || err != nil {
		t.Fatalf("work not adopted: %v", err)
	}
	s.windowNavigationAdopted()
	s.dropWindowNavigation("unsettled")
	if len(reasons) != 2 || reasons[1] != "" || adopted.failed != "" {
		t.Fatalf("reported %v, failed %q", reasons, adopted.failed)
	}
}

// The state is charged once, at least its size, for the profile's one
// navigation provider.
func TestWindowNavigationStateIsCharged(t *testing.T) {
	for _, providers := range []int{0, 1, 2} {
		s := rationalSession(t, Budgets{})
		t.Cleanup(s.cleanup)
		s.profile.ID = "profile"
		catalog := &CompiledCatalog{rules: map[RuleKey]RuleDefinition{}, plans: map[string]Plan{}, phases: map[ProfileID][]catalogPhase{}}
		for i := 0; i < providers; i++ {
			k := RuleKey{"navigation", uint32(i + 1)}
			name := fmt.Sprintf("navigation-%d", i)
			catalog.rules[k] = RuleDefinition{Key: k, Predicate: name}
			catalog.plans[name] = Plan{kind: planContextNavigation, context: &contextPlan{Bindings: &contextBindings{}}}
			catalog.phases["profile"] = append(catalog.phases["profile"], catalogPhase{rule: k})
		}
		s.catalog = catalog
		before := s.retained
		if err := s.indexWindowNavigation(); err != nil {
			t.Fatal(err)
		}
		if providers != 1 {
			if s.navigation != nil || s.retained != before {
				t.Fatalf("%d providers: indexed %v, charged %d", providers, s.navigation != nil, s.retained-before)
			}
			continue
		}
		size := int64(unsafe.Sizeof(windowNavigation{}) + unsafe.Sizeof(contextReader{}))
		if s.navigation == nil || s.retained-before != windowNavigationStateBytes || s.navigation.retained != windowNavigationStateBytes || windowNavigationStateBytes < size {
			t.Fatalf("charged %d, state of %d bytes", s.retained-before, size)
		}
		if err := s.indexWindowNavigation(); err != nil || s.retained-before != windowNavigationStateBytes {
			t.Fatalf("second index charged %d, %v", s.retained-before, err)
		}
	}
}

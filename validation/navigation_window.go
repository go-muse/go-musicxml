package validation

import (
	"context"
	"reflect"
	"sort"
	"unsafe"
)

// windowNavigation is the navigation provider's provisional work of one
// session. The provider's rows read the timeline, which Finish has whole,
// and a few facts of the nodes themselves: a node's listening, a note's cue
// and listen, a sound the timeline did not publish, a barline's repeat or
// ending, a graphic marker's direction, and the ancestors an origin or a
// sound's owner is found through. Each closed window keeps those facts of
// its nodes while they are at hand; Finish builds the rows from them and
// the timeline without reading a window's node again: while it does, every
// read through Session.node is sealed. A node outside windows is read as
// before. What windows keep is the node's own: it
// depends on the node and its bound schema state, never on the timeline,
// so no later fact can change it. One failed assumption drops it all, and
// the provider reads every node.
type windowNavigation struct {
	key    RuleKey
	plan   *contextPlan
	reader *contextReader
	ranges windowNodeRanges
	// notes has one bit per node of each range: set for a note element,
	// whose cue and listen the window read.
	notes [][]uint64
	// captures are the nodes whose facts are kept, in document order.
	captures []navigationCapture
	// under is the current window's nodes inside a sound element.
	under map[NodeID]bool

	// covered counts the windows read, for the observer; retained is what
	// the state holds of the session's charge.
	covered  int
	retained int64
	failed   string
	adopted  bool
}

// navigationCapture is what the rows read of one window's node. Absent
// parts are facts the node does not have.
type navigationCapture struct {
	id NodeID
	// chain is the node's ancestors, nearest first, through the first one
	// outside every window: the walk to an origin or a sound's owner.
	chain     []NodeID
	graphic   *NavigationContextResult
	listening *navigationListeningCapture
	note      *navigationNoteCapture
	sound     *soundPlaybackContext
	barline   *navigationBarlineFacts
}

// navigationListeningCapture is a listening node's statements, players not
// resolved, and whether their targets are distinct.
type navigationListeningCapture struct {
	statements []NavigationListeningStatement
	distinct   Evidence[bool]
}

// navigationNoteCapture is a note's listen statements, players not resolved,
// with its cue's recommendation and whether the targets are distinct. A note
// with no cue and no listen keeps none.
type navigationNoteCapture struct {
	statements            []NavigationNoteListening
	recommended, distinct Evidence[bool]
}

var (
	navigationCaptureBytes     = int64(unsafe.Sizeof(navigationCapture{}))
	navigationBitsBytes        = int64(unsafe.Sizeof([]uint64(nil)))
	windowNavigationStateBytes = allocationSlack(int64(unsafe.Sizeof(windowNavigation{}) + unsafe.Sizeof(contextReader{})))
	// navigationUnderBytes charges one entry of a window's sound map with
	// its share of the map's growth.
	navigationUnderBytes int64 = 64
)

// indexWindowNavigation finds, once per session, the profile's navigation
// provider. A profile has at most one; windows read for no other shape.
func (s *Session) indexWindowNavigation() error {
	if s.navigationIndexed {
		return nil
	}
	s.navigationIndexed = true
	var k *windowNavigation
	providers := 0
	for _, entry := range s.catalog.phases[s.profile.ID] {
		r := s.catalog.rules[entry.rule]
		plan := s.catalog.plans[r.Predicate]
		if plan.kind != planContextNavigation {
			continue
		}
		providers++
		k = &windowNavigation{key: entry.rule, plan: plan.context}
	}
	if providers != 1 || k.plan == nil || k.plan.Bindings == nil {
		return nil
	}
	if err := s.retain(windowNavigationStateBytes); err != nil {
		return err
	}
	k.retained = windowNavigationStateBytes
	k.reader = &contextReader{s: s, b: k.plan.Bindings}
	s.navigation = k
	return nil
}

// unreadWindowNavigation ends the work at a window that closed without being
// read: Finish would have to read its nodes.
func (s *Session) unreadWindowNavigation() error {
	if s.strategy != strategyWindowed || s.resourceSnapshot || windowNavigationOff {
		return nil
	}
	if err := s.indexWindowNavigation(); err != nil {
		return err
	}
	s.dropWindowNavigation("unbound")
	return nil
}

// navigationNoteName is the element whose cue and listen a window reads.
var navigationNoteName = QName{Local: "note"}

// evaluateWindowNavigation keeps what the rows read of a closed, bound
// window's nodes.
func (s *Session) evaluateWindowNavigation(ctx context.Context, w evaluationWindow) error {
	if s.strategy != strategyWindowed || s.resourceSnapshot || windowNavigationOff || w.end <= w.first {
		return nil
	}
	if err := s.indexWindowNavigation(); err != nil {
		return err
	}
	k := s.navigation
	if k == nil || k.failed != "" || k.adopted {
		return nil
	}
	r := k.reader
	r.ctx, r.err = ctx, nil
	err := k.read(ctx, s, w)
	if r.err != nil && err == nil {
		err = r.err
	}
	r.ctx, r.err = nil, nil
	// The window's sound map ends with the window.
	s.releaseFactBytes(int64(len(k.under)) * navigationUnderBytes)
	k.under = nil
	if err != nil {
		return err
	}
	k.covered++
	return nil
}

func (k *windowNavigation) read(ctx context.Context, s *Session, w evaluationWindow) error {
	r := k.reader
	added, err := k.ranges.add(s, w)
	if err != nil {
		return err
	}
	k.retained += added
	if err := k.growNotes(s, w); err != nil {
		return err
	}
	for _, id := range s.sequence[w.first:w.end] {
		n := s.node(id)
		c := navigationCapture{id: id}
		keep := false
		if kind, role := navigationGraphicKind(r, n); kind != "" {
			v := navigationGraphicValue(r, n, kind, role)
			c.graphic, keep = &v, true
		}
		if r.matches(n, contextNavListening) {
			statements, err := navigationListeningStatements(r, n)
			if err != nil {
				return err
			}
			c.listening = &navigationListeningCapture{statements: statements, distinct: navigationListeningDistinct(r, n, statements)}
			keep = true
		}
		if n.header.Name == navigationNoteName {
			k.markNote(id)
			statements, recommended, distinct, err := navigationNoteListeningStatements(r, n)
			if err != nil {
				return err
			}
			if len(statements) != 0 || !navigationKnownTrue(recommended) || !navigationKnownTrue(distinct) {
				c.note, keep = &navigationNoteCapture{statements: statements, recommended: recommended, distinct: distinct}, true
			}
		}
		sound := r.matches(n, contextNavRawSound)
		if sound {
			v := navigationRawSoundFields(r, n)
			c.sound, keep = &v, true
		}
		// A sound and everything inside it may be asked for its owning
		// sound: they keep their ancestors.
		if sound || k.under[n.header.Parent] {
			if err := s.retain(navigationUnderBytes); err != nil {
				return err
			}
			if k.under == nil {
				k.under = make(map[NodeID]bool)
			}
			k.under[id] = true
			keep = true
		}
		if r.matches(n, contextBarlineRepeat) || r.matches(n, contextBarlineEnding) {
			f := navigationReadBarline(r, n)
			c.barline, keep = &f, true
		}
		if r.err != nil {
			return r.err
		}
		if !keep {
			continue
		}
		for a := n.header.Parent; ; {
			if !r.step(1) {
				return r.err
			}
			c.chain = append(c.chain, a)
			if !k.ranges.contains(a) {
				break
			}
			a = s.node(a).header.Parent
		}
		if err := k.keep(ctx, s, c); err != nil {
			return err
		}
	}
	return nil
}

func navigationKnownTrue(v Evidence[bool]) bool {
	return v.State == EvidenceKnown && v.Value
}

// navigationCaptureHeld is what a capture holds beyond its slot in the list.
// Each kept part is measured as the public result that carries the same
// values, with its own struct besides.
func navigationCaptureHeld(ctx context.Context, s *Session, c navigationCapture) (int64, error) {
	n := int64(cap(c.chain)) * int64(unsafe.Sizeof(NodeID(0)))
	var parts []any
	if c.graphic != nil {
		parts = append(parts, *c.graphic)
	}
	if c.listening != nil {
		n += int64(unsafe.Sizeof(navigationListeningCapture{}))
		parts = append(parts, NavigationContextResult{Listening: c.listening.statements, TargetsDistinct: c.listening.distinct})
	}
	if c.note != nil {
		n += int64(unsafe.Sizeof(navigationNoteCapture{}))
		parts = append(parts, NavigationContextResult{NoteListening: c.note.statements, RecommendedAssess: c.note.recommended, TargetsDistinct: c.note.distinct})
	}
	if c.sound != nil {
		parts = append(parts, *c.sound)
	}
	if c.barline != nil {
		b := c.barline
		n += int64(unsafe.Sizeof(navigationBarlineFacts{}))
		parts = append(parts, NavigationContextResult{Direction: b.direction, Times: b.times, AfterJump: b.afterJump, EndingNumber: b.endingNumber, Label: b.endingType})
	}
	for _, part := range parts {
		m, err := retainedProjectionBytes(ctx, s, reflect.ValueOf(part))
		if err != nil {
			return 0, err
		}
		n += m
	}
	return allocationSlack(n), nil
}

// keep charges a capture and adds it to the list.
func (k *windowNavigation) keep(ctx context.Context, s *Session, c navigationCapture) error {
	n, err := navigationCaptureHeld(ctx, s, c)
	if err != nil {
		return err
	}
	if len(k.captures) == cap(k.captures) {
		grown := max(8, 2*cap(k.captures))
		if err := s.retain(int64(grown) * navigationCaptureBytes); err != nil {
			return err
		}
		next := make([]navigationCapture, len(k.captures), grown)
		copy(next, k.captures)
		s.releaseFactBytes(int64(cap(k.captures)) * navigationCaptureBytes)
		k.retained += int64(grown-cap(k.captures)) * navigationCaptureBytes
		k.captures = next
	}
	if err := s.retain(n); err != nil {
		return err
	}
	k.retained += n
	k.captures = append(k.captures, c)
	return nil
}

// growNotes gives the last range a bit for every node of window w.
func (k *windowNavigation) growNotes(s *Session, w evaluationWindow) error {
	ranges := k.ranges.list
	if len(k.notes) < len(ranges) {
		if len(k.notes) == cap(k.notes) {
			grown := max(4, 2*cap(k.notes))
			if err := s.retain(int64(grown) * navigationBitsBytes); err != nil {
				return err
			}
			next := make([][]uint64, len(k.notes), grown)
			copy(next, k.notes)
			s.releaseFactBytes(int64(cap(k.notes)) * navigationBitsBytes)
			k.retained += int64(grown-cap(k.notes)) * navigationBitsBytes
			k.notes = next
		}
		k.notes = append(k.notes, nil)
	}
	last := ranges[len(ranges)-1]
	words := int((last.end - last.first + 63) / 64)
	bits := k.notes[len(k.notes)-1]
	if words <= cap(bits) {
		k.notes[len(k.notes)-1] = bits[:words]
		return nil
	}
	grown := max(words, 2*cap(bits))
	if err := s.retain(int64(grown) * 8); err != nil {
		return err
	}
	next := make([]uint64, words, grown)
	copy(next, bits)
	s.releaseFactBytes(int64(cap(bits)) * 8)
	k.retained += int64(grown-cap(bits)) * 8
	k.notes[len(k.notes)-1] = next
	return nil
}

func (k *windowNavigation) markNote(id NodeID) {
	i := len(k.notes) - 1
	at := id - k.ranges.list[i].first
	k.notes[i][at/64] |= 1 << (at % 64)
}

// noteSearched reports whether a window read the cue and listen of node id.
func (k *windowNavigation) noteSearched(id NodeID) bool {
	list := k.ranges.list
	i := sort.Search(len(list), func(i int) bool { return list[i].end > id })
	if i == len(list) || list[i].first > id {
		return false
	}
	at := id - list[i].first
	return k.notes[i][at/64]&(1<<(at%64)) != 0
}

// capture is what a window kept of node id, or nil.
func (k *windowNavigation) capture(id NodeID) *navigationCapture {
	i := sort.Search(len(k.captures), func(i int) bool { return k.captures[i].id >= id })
	if i < len(k.captures) && k.captures[i].id == id {
		return &k.captures[i]
	}
	return nil
}

// walk visits a window's node id and its ancestors, as the walk through
// the nodes visits them, until visit reports it is done; past the kept
// ancestors it reads the nodes outside windows.
func (k *windowNavigation) walk(s *Session, id NodeID, visit func(NodeID) (bool, error)) error {
	c := k.capture(id)
	if c == nil || len(c.chain) == 0 {
		if s.navigationContract == nil {
			s.navigationContract = contract("window navigation", "a window's node was walked without its ancestors")
		}
		return nil
	}
	if done, err := visit(id); done || err != nil {
		return err
	}
	for _, a := range c.chain {
		if done, err := visit(a); done || err != nil {
			return err
		}
	}
	for n := s.node(c.chain[len(c.chain)-1]); n != nil; {
		n = s.node(n.header.Parent)
		if n == nil {
			return nil
		}
		if done, err := visit(n.header.ID); done || err != nil {
			return err
		}
	}
	return nil
}

// navigationParent is the parent of node id, from what a window kept of it
// when a window covered it; ok is false for a node the session does not
// hold. k is nil when no window's work is adopted.
func navigationParent(s *Session, id NodeID, k *windowNavigation) (NodeID, bool) {
	if k != nil && k.ranges.contains(id) {
		c := k.capture(id)
		if c == nil || len(c.chain) == 0 {
			if s.navigationContract == nil {
				s.navigationContract = contract("window navigation", "a window's node was walked without its ancestors")
			}
			return 0, false
		}
		return c.chain[0], true
	}
	if n := s.node(id); n != nil {
		return n.header.Parent, true
	}
	return 0, false
}

// origin is contextRepeatOrigin for a window's node.
func (k *windowNavigation) origin(ctx context.Context, s *Session, timeline *timelineService, id NodeID) (timelineEventFact, error) {
	var found timelineEventFact
	ok := false
	err := k.walk(s, id, func(a NodeID) (bool, error) {
		if err := s.step(ctx, 1); err != nil {
			return true, err
		}
		found, ok = timeline.fact(a)
		return ok, nil
	})
	if err != nil {
		return timelineEventFact{}, err
	}
	if ok {
		return found, nil
	}
	gap := stateUnknown[musicalPosition]("context-origin-unavailable")
	return timelineEventFact{Origin: gap, Position: gap, Part: stateUnknown[NodeRef]("context-part-unavailable")}, nil
}

// soundOwner is navigationSoundOwner for a window's node.
func (k *windowNavigation) soundOwner(ctx context.Context, s *Session, timeline *timelineService, id NodeID) (NodeID, error) {
	owner := NodeID(0)
	err := k.walk(s, id, func(a NodeID) (bool, error) {
		if a == 0 {
			return true, nil
		}
		if err := s.step(ctx, 1); err != nil {
			return true, err
		}
		if _, ok := timeline.Playback.Sounds[a]; ok {
			owner = a
			return true, nil
		}
		return false, nil
	})
	return owner, err
}

// confirmWindowNavigation names the assumption of the windows' work that
// failed, or nothing.
func (s *Session) confirmWindowNavigation(ctx context.Context, k *windowNavigation, timeline *timelineService) (string, error) {
	// A window's nodes are told from the others by identity: a range of
	// identities is a range of the document only if identities follow
	// document order, as the adapters give them.
	for i := 1; i < len(s.sequence); i++ {
		if err := s.step(ctx, 1); err != nil {
			return "", err
		}
		if s.sequence[i] <= s.sequence[i-1] {
			return "unordered", nil
		}
	}
	// A window read the cue and listen of its note elements; a playback
	// note of any other element would have been read nowhere.
	for _, r := range k.ranges.list {
		for id := r.first; id < r.end; id++ {
			if err := s.step(ctx, 1); err != nil {
				return "", err
			}
			if timeline.hasPlaybackNote(id) && !k.noteSearched(id) {
				return "note", nil
			}
		}
	}
	return "", nil
}

// adoptWindowNavigation gives the provider what windows kept, if everything
// they assumed holds; the provider then reads no node of a window, which the
// seal on Session.node holds it to, and ends the work with
// windowNavigationAdopted. Otherwise the work is dropped and
// it returns nil: the provider reads every node.
func (s *Session) adoptWindowNavigation(ctx context.Context, key RuleKey, p *contextPlan, timeline *timelineService) (*windowNavigation, error) {
	k := s.navigation
	if k == nil || k.key != key || k.plan != p || k.adopted || k.failed != "" {
		return nil, nil
	}
	if windowNavigationTamper == "note" {
		for _, bits := range k.notes {
			clear(bits)
		}
	}
	reason, err := s.confirmWindowNavigation(ctx, k, timeline)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		s.dropWindowNavigation(reason)
		return nil, nil
	}
	s.navigationSealed = true
	if windowNavigationTamper == "sealed" && len(k.ranges.list) != 0 {
		s.node(k.ranges.list[0].first)
	}
	if windowNavigationTamper == "chain" {
		for i := range k.captures {
			k.captures[i].chain = nil
		}
	}
	return k, nil
}

// sealedRead reports a read, in Finish, of a node some window covered.
func (k *windowNavigation) sealedRead(s *Session, id NodeID) {
	if k.ranges.contains(id) && s.navigationContract == nil {
		s.navigationContract = contract("window navigation", "Finish read a node of a closed window")
	}
}

// endNodeSeal lifts k's seal on Session.node: the provider's reads are done,
// or it failed and the session ends the work.
func (s *Session) endNodeSeal(k *windowNavigation) {
	if s.navigation == k {
		s.navigationSealed = false
	}
}

// windowNavigationAdopted ends the provisional state and releases its
// charge: the rows built from it are the provider's now.
func (s *Session) windowNavigationAdopted() {
	k := s.navigation
	covered := k.covered
	s.releaseWindowNavigation(k)
	k.adopted = true
	if windowNavigationObserver != nil {
		windowNavigationObserver("", covered)
	}
}

// dropWindowNavigation forgets what windows kept and releases its charge.
func (s *Session) dropWindowNavigation(reason string) {
	k := s.navigation
	if k == nil || k.adopted || k.failed != "" {
		return
	}
	covered := k.covered
	s.releaseWindowNavigation(k)
	k.failed = reason
	if windowNavigationObserver != nil {
		windowNavigationObserver(reason, covered)
	}
}

func (s *Session) releaseWindowNavigation(k *windowNavigation) {
	if windowNavigationTamper == "retained" {
		k.retained -= 1 << 40
	}
	if k.retained > 0 {
		s.releaseFactBytes(k.retained)
	} else if k.retained < 0 && s.navigationContract == nil {
		s.navigationContract = contract("window navigation", "released more than it retained")
	}
	k.retained = 0
	s.endNodeSeal(k)
	k.ranges = windowNodeRanges{}
	k.notes, k.captures, k.under = nil, nil, nil
	k.reader = nil
}

var windowNavigationOff bool

func setWindowNavigationOff(off bool) bool {
	previous := windowNavigationOff
	windowNavigationOff = off
	return previous
}

var windowNavigationTamper string

func setWindowNavigationTamper(tamper string) string {
	previous := windowNavigationTamper
	windowNavigationTamper = tamper
	return previous
}

// windowNavigationObserver sees how the windows' work ended: with no reason
// when Finish adopted it, otherwise with the assumption that failed, and the
// number of windows read.
var windowNavigationObserver func(reason string, covered int)

func setWindowNavigationObserver(observer func(string, int)) func(string, int) {
	previous := windowNavigationObserver
	windowNavigationObserver = observer
	return previous
}

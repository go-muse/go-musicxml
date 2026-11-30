package validation

import (
	"context"
	"sort"
	"unsafe"
)

// windowRepeats is the repeats provider's provisional work of one session.
// The provider's records are the beat, measure and slash repeats of the
// document; a document with none publishes nothing, and its provider's
// result depends on nothing else. Each closed window is searched for such a
// repeat while its nodes are at hand. When no window holds one, Finish reads
// only the nodes outside windows and never a window's node again; a window
// that holds one, or any other failed assumption, leaves the provider to
// read the whole document as the buffered provider does.
type windowRepeats struct {
	key    RuleKey
	plan   *contextPlan
	reader *contextReader
	ranges windowNodeRanges
	// covered counts the windows searched, for the observer; retained is
	// what the state holds of the session's charge.
	covered  int
	retained int64
	failed   string
	adopted  bool
}

// windowNodeRange is a run of adjacent windows under one parent, as the
// identities of its nodes.
type windowNodeRange struct {
	first, end NodeID
}

// windowNodeRanges notes the nodes windows covered; adjacent windows make
// one range.
type windowNodeRanges struct {
	list []windowNodeRange
}

var (
	windowNodeRangeBytes    = int64(unsafe.Sizeof(windowNodeRange{}))
	windowRepeatsStateBytes = allocationSlack(int64(unsafe.Sizeof(windowRepeats{}) + unsafe.Sizeof(contextReader{})))
)

// add notes the nodes of w and returns the charge it added.
func (x *windowNodeRanges) add(s *Session, w evaluationWindow) (int64, error) {
	first, end := s.sequence[w.first], s.sequence[w.end-1]+1
	if n := len(x.list); n != 0 && x.list[n-1].end == first {
		x.list[n-1].end = end
		return 0, nil
	}
	added := int64(0)
	if len(x.list) == cap(x.list) {
		grown := max(8, 2*cap(x.list))
		if err := s.retain(int64(grown) * windowNodeRangeBytes); err != nil {
			return 0, err
		}
		next := make([]windowNodeRange, len(x.list), grown)
		copy(next, x.list)
		s.releaseFactBytes(int64(cap(x.list)) * windowNodeRangeBytes)
		added = int64(grown-cap(x.list)) * windowNodeRangeBytes
		x.list = next
	}
	x.list = append(x.list, windowNodeRange{first: first, end: end})
	return added, nil
}

// contains reports whether a window covered the node.
func (x *windowNodeRanges) contains(id NodeID) bool {
	at := sort.Search(len(x.list), func(i int) bool { return x.list[i].end > id })
	return at < len(x.list) && x.list[at].first <= id
}

// indexWindowRepeats finds, once per session, the profile's repeats
// provider. A profile has at most one; windows search for no other shape.
func (s *Session) indexWindowRepeats() error {
	if s.repeatsIndexed {
		return nil
	}
	s.repeatsIndexed = true
	var k *windowRepeats
	providers := 0
	for _, entry := range s.catalog.phases[s.profile.ID] {
		r := s.catalog.rules[entry.rule]
		plan := s.catalog.plans[r.Predicate]
		if plan.kind != planContextRepeats {
			continue
		}
		providers++
		k = &windowRepeats{key: entry.rule, plan: plan.context}
	}
	if providers != 1 || k.plan == nil || k.plan.Bindings == nil {
		return nil
	}
	if err := s.retain(windowRepeatsStateBytes); err != nil {
		return err
	}
	k.retained = windowRepeatsStateBytes
	k.reader = &contextReader{s: s, b: k.plan.Bindings}
	s.repeats = k
	return nil
}

// contextRepeatKind is the repeat a node is, or nothing.
func contextRepeatKind(r *contextReader, n *factNode) RepeatStyleKind {
	switch {
	case r.matches(n, contextBeatRepeat):
		return RepeatStyleBeat
	case r.matches(n, contextMeasureRepeat):
		return RepeatStyleMeasure
	case r.matches(n, contextSlashRepeat):
		return RepeatStyleSlash
	}
	return ""
}

// unreadWindowRepeats ends the search at a window that closed without being
// read: Finish would have to read its nodes.
func (s *Session) unreadWindowRepeats() error {
	if s.strategy != strategyWindowed || s.resourceSnapshot || windowRepeatsOff {
		return nil
	}
	if err := s.indexWindowRepeats(); err != nil {
		return err
	}
	s.dropWindowRepeats("unbound")
	return nil
}

// evaluateWindowRepeats searches a closed, bound window for a repeat.
func (s *Session) evaluateWindowRepeats(ctx context.Context, w evaluationWindow) error {
	if s.strategy != strategyWindowed || s.resourceSnapshot || windowRepeatsOff || w.end <= w.first {
		return nil
	}
	if err := s.indexWindowRepeats(); err != nil {
		return err
	}
	k := s.repeats
	if k == nil || k.failed != "" || k.adopted {
		return nil
	}
	r := k.reader
	r.ctx, r.err = ctx, nil
	found := false
	for _, id := range s.sequence[w.first:w.end] {
		found = contextRepeatKind(r, s.node(id)) != ""
		if r.err != nil || found {
			break
		}
	}
	err := r.err
	r.ctx, r.err = nil, nil
	if err != nil {
		return err
	}
	if found && windowRepeatsTamper == "outside" {
		// A test's way to leave a repeat outside every window: the window
		// counts as searched, and its nodes as outside windows.
		k.covered++
		return nil
	}
	if found {
		s.dropWindowRepeats("present")
		return nil
	}
	added, err := k.ranges.add(s, w)
	if err != nil {
		return err
	}
	k.retained += added
	k.covered++
	return nil
}

// confirmWindowRepeats names the assumption of the windows' search that
// failed, or nothing.
func (s *Session) confirmWindowRepeats(ctx context.Context) (string, error) {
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
	return "", nil
}

// adoptWindowRepeats reports whether the windows' search holds for the
// provider: no searched window held a repeat, and no node outside the
// searched windows is one. The provider then has no record and reads no
// node of a searched window: the reader returned seals them until the
// provider ends the work with windowRepeatsAdopted. Otherwise the work is
// dropped, no reader is returned and the provider reads the whole document.
// A window that closed unread dropped the work already; were one left, its
// nodes would be outside the searched windows and read here.
func (s *Session) adoptWindowRepeats(ctx context.Context, key RuleKey, p *contextPlan) (windowSealer, error) {
	k := s.repeats
	if k == nil || k.key != key || k.plan != p || k.adopted || k.failed != "" {
		return nil, nil
	}
	reason, err := s.confirmWindowRepeats(ctx)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		s.dropWindowRepeats(reason)
		return nil, nil
	}
	r := &contextReader{ctx: ctx, s: s, b: p.Bindings, sealed: k}
	for _, id := range s.sequence {
		if k.ranges.contains(id) {
			continue
		}
		kind := contextRepeatKind(r, s.node(id))
		if r.err != nil {
			return nil, r.err
		}
		if kind != "" {
			s.dropWindowRepeats("outside")
			return nil, nil
		}
	}
	return k, nil
}

// sealedRead reports a read, in Finish, of a node some window covered.
func (k *windowRepeats) sealedRead(s *Session, id NodeID) {
	if k.ranges.contains(id) && s.repeatsContract == nil {
		s.repeatsContract = contract("window repeats", "Finish read a node of a closed window")
	}
}

// windowRepeatsAdopted ends the provisional state and releases its charge.
func (s *Session) windowRepeatsAdopted() {
	k := s.repeats
	covered := k.covered
	s.releaseWindowRepeats(k)
	k.adopted = true
	if windowRepeatsObserver != nil {
		windowRepeatsObserver("", covered)
	}
}

// dropWindowRepeats forgets what windows searched and releases its charge.
func (s *Session) dropWindowRepeats(reason string) {
	k := s.repeats
	if k == nil || k.adopted || k.failed != "" {
		return
	}
	covered := k.covered
	s.releaseWindowRepeats(k)
	k.failed = reason
	if windowRepeatsObserver != nil {
		windowRepeatsObserver(reason, covered)
	}
}

func (s *Session) releaseWindowRepeats(k *windowRepeats) {
	if windowRepeatsTamper == "retained" {
		k.retained -= 1 << 40
	}
	if k.retained > 0 {
		s.releaseFactBytes(k.retained)
	} else if k.retained < 0 && s.repeatsContract == nil {
		s.repeatsContract = contract("window repeats", "released more than it retained")
	}
	k.retained = 0
	k.ranges = windowNodeRanges{}
	k.reader = nil
}

var windowRepeatsOff bool

func setWindowRepeatsOff(off bool) bool {
	previous := windowRepeatsOff
	windowRepeatsOff = off
	return previous
}

var windowRepeatsTamper string

func setWindowRepeatsTamper(tamper string) string {
	previous := windowRepeatsTamper
	windowRepeatsTamper = tamper
	return previous
}

// windowRepeatsObserver sees how the windows' work ended: with no reason
// when Finish adopted it, otherwise with the assumption that failed, and the
// number of windows searched.
var windowRepeatsObserver func(reason string, covered int)

func setWindowRepeatsObserver(observer func(string, int)) func(string, int) {
	previous := windowRepeatsObserver
	windowRepeatsObserver = observer
	return previous
}

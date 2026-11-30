package musicxml

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-muse/musicxml/validation"
)

const navigationWindowAttributes = `<attributes><divisions>1</divisions><key><fifths>0</fifths></key><time><beats>4</beats><beat-type>4</beat-type></time><clef><sign>G</sign><line>2</line></clef></attributes>`

// navigationWindowBar is a measure of four quarters with the given content
// before them and after them.
func navigationWindowBar(before, after string) string {
	return before + strings.Repeat(`<note><pitch><step>C</step><octave>4</octave></pitch><duration>1</duration><voice>1</voice><type>quarter</type></note>`, 4) + after
}

// navigationWindowListenNote is a quarter note with a cue or listen.
func navigationWindowListenNote(cue bool, listen string) string {
	c := ""
	if cue {
		c = `<cue/>`
	}
	return `<note>` + c + `<pitch><step>D</step><octave>4</octave></pitch><duration>1</duration><voice>1</voice><type>quarter</type>` + listen + `</note>`
}

const navigationWindowScorePart = `<score-part id="%[1]s"><part-name>%[1]s</part-name><score-instrument id="%[1]s-I1"><instrument-name>A</instrument-name></score-instrument><player id="%[1]s-p1"><player-name>One</player-name></player><midi-instrument id="%[1]s-I1"><midi-channel>1</midi-channel><midi-program>1</midi-program></midi-instrument></score-part>`

// navigationWindowScore is a partwise score; each part is its measures.
func navigationWindowScore(parts ...[]string) []byte {
	var list, body strings.Builder
	for i, measures := range parts {
		id := fmt.Sprintf("P%d", i+1)
		fmt.Fprintf(&list, navigationWindowScorePart, id)
		body.WriteString(`<part id="` + id + `">`)
		for j, m := range measures {
			fmt.Fprintf(&body, `<measure number="%d">`, j+1)
			if j == 0 {
				body.WriteString(navigationWindowAttributes)
			}
			body.WriteString(m + `</measure>`)
		}
		body.WriteString(`</part>`)
	}
	return []byte(`<score-partwise version="4.0"><part-list>` + list.String() + `</part-list>` + body.String() + `</score-partwise>`)
}

// navigationWindowPart is n plain measures with some replaced.
func navigationWindowPart(n int, replace map[int]string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = navigationWindowBar("", "")
		if m, ok := replace[i]; ok {
			out[i] = m
		}
	}
	return out
}

const (
	navigationWindowForward  = `<barline location="left"><bar-style>heavy-light</bar-style><repeat direction="forward"/></barline>`
	navigationWindowBackward = `<barline location="right"><bar-style>light-heavy</bar-style><repeat direction="backward"/></barline>`
)

func navigationWindowEnding(number, typ, location, extra string) string {
	return `<barline location="` + location + `">` + extra + `<ending number="` + number + `" type="` + typ + `"/></barline>`
}

func navigationWindowDirection(types, sound string) string {
	return `<direction placement="above"><direction-type>` + types + `</direction-type>` + sound + `</direction>`
}

// navigationWindowRiskCases are documents whose navigation a later measure
// or part decides, and documents whose windows cannot be adopted, with the
// end each gives the windows' work.
func navigationWindowRiskCases() (map[string][]byte, map[string]string) {
	bar := navigationWindowBar("", "")
	cases := map[string][]byte{
		"plain": navigationWindowScore(navigationWindowPart(4, nil)),
		"repeat-with-endings": navigationWindowScore(navigationWindowPart(5, map[int]string{
			0: navigationWindowBar(navigationWindowForward, ""),
			1: navigationWindowBar(navigationWindowEnding("1", "start", "left", ""), navigationWindowEnding("1", "stop", "right", `<bar-style>light-heavy</bar-style>`)+`<barline location="right"><repeat direction="backward"/></barline>`),
			2: navigationWindowBar(navigationWindowEnding("2", "start", "left", ""), navigationWindowEnding("2", "discontinue", "right", "")),
		})),
		"nested-repeats": navigationWindowScore(navigationWindowPart(6, map[int]string{
			0: navigationWindowBar(navigationWindowForward, ""),
			1: navigationWindowBar(navigationWindowForward, ""),
			2: navigationWindowBar("", navigationWindowBackward),
			4: navigationWindowBar("", navigationWindowBackward),
		})),
		"repeat-without-start": navigationWindowScore(navigationWindowPart(3, map[int]string{1: navigationWindowBar("", `<barline location="right"><repeat direction="backward" times="3"/></barline>`)})),
		"dal-segno-al-coda": navigationWindowScore(navigationWindowPart(6, map[int]string{
			1: navigationWindowBar(navigationWindowDirection(`<segno/>`, `<sound segno="s1"/>`), ""),
			2: navigationWindowBar("", navigationWindowDirection(`<words>To Coda</words>`, `<sound tocoda="c1"/>`)),
			3: navigationWindowBar("", navigationWindowDirection(`<words>D.S. al Coda</words>`, `<sound dalsegno="s1"/>`)),
			4: navigationWindowBar(navigationWindowDirection(`<coda/>`, `<sound coda="c1"/>`), ""),
		})),
		"to-coda-without-coda": navigationWindowScore(navigationWindowPart(4, map[int]string{
			1: navigationWindowBar("", navigationWindowDirection(`<words>To Coda</words>`, `<sound tocoda="c9"/>`)),
		})),
		"duplicate-segno": navigationWindowScore(navigationWindowPart(5, map[int]string{
			1: navigationWindowBar(navigationWindowDirection(`<segno/>`, `<sound segno="s1"/>`), ""),
			2: navigationWindowBar(navigationWindowDirection(`<segno/>`, `<sound segno="s1"/>`), ""),
			3: navigationWindowBar("", `<sound dalsegno="s1"/>`),
		})),
		"da-capo-al-fine": navigationWindowScore(navigationWindowPart(5, map[int]string{
			1: navigationWindowBar("", navigationWindowDirection(`<words>Fine</words>`, `<sound fine="yes"/>`)),
			3: navigationWindowBar("", navigationWindowDirection(`<words>D.C. al Fine</words>`, `<sound dacapo="yes"/>`)),
		})),
		"jump-mid-measure": navigationWindowScore(navigationWindowPart(4, map[int]string{
			0: navigationWindowBar(navigationWindowDirection(`<segno/>`, `<sound segno="s1"/>`), ""),
			2: `<note><pitch><step>E</step><octave>4</octave></pitch><duration>2</duration><voice>1</voice><type>half</type></note><sound dalsegno="s1"/><note><pitch><step>F</step><octave>4</octave></pitch><duration>2</duration><voice>1</voice><type>half</type></note>`,
		})),
		"instrument-change-in-repeat": navigationWindowScore(navigationWindowPart(4, map[int]string{
			0: navigationWindowBar(navigationWindowForward, ""),
			1: navigationWindowBar(`<sound><instrument-change id="P1-I1"><instrument-sound>keyboard.piano</instrument-sound></instrument-change><midi-instrument id="P1-I1"><midi-program>5</midi-program></midi-instrument></sound>`, navigationWindowBackward),
		})),
		"listening": navigationWindowScore(navigationWindowPart(4, map[int]string{
			1: navigationWindowBar(`<direction><direction-type><words>sync</words></direction-type><listening><sync type="event" player="P1-p1" latency="5"/><other-listening type="x" player="P1-p1" time-only="1">v</other-listening></listening></direction>`, ""),
			2: `<listening><sync type="none"/></listening>` + navigationWindowListenNote(false, `<listen><assess type="no" player="P1-p1"/><wait player="nobody"/><other-listen type="t">v</other-listen></listen>`) + navigationWindowListenNote(true, "") + navigationWindowListenNote(false, `<listen><wait time-only="1"/><wait time-only="1"/></listen>`) + navigationWindowListenNote(false, ""),
		})),
		// A listening whose two statements name one target.
		"listening-duplicate-targets": navigationWindowScore(navigationWindowPart(3, map[int]string{
			1: navigationWindowBar(`<listening><sync type="event" player="P1-p1"/><sync type="event" player="P1-p1"/></listening>`, ""),
		})),
		// An ending stops in the barline that repeats back.
		"ending-stop-with-backward": navigationWindowScore(navigationWindowPart(4, map[int]string{
			0: navigationWindowBar(navigationWindowForward, ""),
			1: navigationWindowBar(navigationWindowEnding("1", "start", "left", ""), `<barline location="right"><ending number="1" type="stop"/><repeat direction="backward"/></barline>`),
			2: navigationWindowBar(navigationWindowEnding("2", "start", "left", ""), navigationWindowEnding("2", "stop", "right", "")),
		})),
		"graphic-without-sound": navigationWindowScore(navigationWindowPart(3, map[int]string{1: navigationWindowBar(navigationWindowDirection(`<coda/>`, ""), "")})),
		"two-parts": navigationWindowScore(navigationWindowPart(5, map[int]string{0: navigationWindowBar(navigationWindowForward, ""), 4: navigationWindowBar("", navigationWindowBackward)}),
			navigationWindowPart(3, map[int]string{1: navigationWindowBar("", navigationWindowDirection(`<words>D.C.</words>`, `<sound dacapo="yes"/>`))})),
		"long-part-one-repeat-at-end": navigationWindowScore(navigationWindowPart(200, map[int]string{198: navigationWindowBar(navigationWindowForward, ""), 199: navigationWindowBar("", navigationWindowBackward)})),
		// A window whose binding proves a failure is not read.
		"unbound-window": navigationWindowScore(navigationWindowPart(4, map[int]string{1: navigationWindowBar(navigationWindowForward, `<unexpected/>`), 2: navigationWindowBar("", navigationWindowBackward)})),
		// The row of a repeat at an unknown position keeps what its own
		// barline's ending says.
		"unknown-position-ending-stop": navigationWindowScore(navigationWindowPart(4, map[int]string{
			0: navigationWindowBar(navigationWindowForward, ""),
			1: `<backup><duration>9</duration></backup>` + navigationWindowBar(navigationWindowEnding("1", "start", "left", ""), `<barline location="right"><ending number="1" type="stop"/><repeat direction="backward"/></barline>`),
		})),
		"unknown-position": navigationWindowScore(navigationWindowPart(4, map[int]string{1: `<backup><duration>9</duration></backup>` + navigationWindowBar(navigationWindowForward, ""), 2: navigationWindowBar("", navigationWindowBackward)})),
		"timewise": []byte(`<score-timewise version="4.0"><part-list>` + fmt.Sprintf(navigationWindowScorePart, "P1") + `</part-list>` +
			`<measure number="1"><part id="P1">` + navigationWindowAttributes + navigationWindowBar(navigationWindowForward, "") + `</part></measure>` +
			`<measure number="2"><part id="P1">` + navigationWindowBar(navigationWindowDirection(`<segno/>`, `<sound segno="s1"/>`), navigationWindowBackward) + `</part></measure>` +
			`<measure number="3"><part id="P1">` + bar + `<sound dalsegno="s1"/></part></measure></score-timewise>`),
	}
	whole := navigationWindowScore(navigationWindowPart(5, map[int]string{0: navigationWindowBar(navigationWindowForward, ""), 3: navigationWindowBar("", navigationWindowBackward)}))
	cases["truncated-in-repeat"] = whole[:bytes.Index(whole, []byte(`<measure number="3">`))+60]
	expected := map[string]string{
		"plain":                        "",
		"repeat-with-endings":          "",
		"nested-repeats":               "",
		"repeat-without-start":         "",
		"dal-segno-al-coda":            "",
		"to-coda-without-coda":         "",
		"duplicate-segno":              "",
		"da-capo-al-fine":              "",
		"jump-mid-measure":             "",
		"instrument-change-in-repeat":  "",
		"listening":                    "",
		"listening-duplicate-targets":  "",
		"ending-stop-with-backward":    "",
		"graphic-without-sound":        "",
		"two-parts":                    "",
		"long-part-one-repeat-at-end":  "",
		"unbound-window":               "unbound",
		"unknown-position":             "",
		"unknown-position-ending-stop": "",
		"timewise":                     "",
		"truncated-in-repeat":          "unsettled",
	}
	return cases, expected
}

// navigationWindowReasons runs the windowed reports of data, collecting how
// the windows' work ended.
func navigationWindowReasons(t *testing.T, name string, data []byte) (map[string]string, []string) {
	t.Helper()
	var reasons []string
	previous := validationSetWindowNavigationObserver(func(reason string, _ int) {
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	})
	defer validationSetWindowNavigationObserver(previous)
	return windowedReports(t, name, data), reasons
}

// TestWindowNavigationRiskCases compares the two strategies on documents
// whose navigation a later measure or part decides, and on documents whose
// windows cannot be adopted; each ends the windows' work as expected.
func TestWindowNavigationRiskCases(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	cases, expected := navigationWindowRiskCases()
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			previous := validationSetWindowedStrategy(false)
			buffered := windowedReports(t, name, data)
			validationSetWindowedStrategy(true)
			windowed, reasons := navigationWindowReasons(t, name, data)
			validationSetWindowedStrategy(previous)
			for label, want := range buffered {
				if windowed[label] != want {
					t.Errorf("%s: windowed report differs from buffered", label)
				}
			}
			want := expected[name]
			if !slices.Contains(reasons, want) {
				t.Fatalf("the windows' work ended with %q, want %q", reasons, want)
			}
			for _, reason := range reasons {
				// Truncated input ends some entry points before Finish
				// evaluates the provider; a model holds no element the
				// source does not declare, so its windows bind.
				if reason != want && reason != "unsettled" && !(want == "unbound" && reason == "") {
					t.Fatalf("the windows' work ended with %q, want %q", reasons, want)
				}
			}
		})
	}
}

// A window whose rules are not evaluated is not read: the work ends unbound
// and the reports are the same.
func TestWindowNavigationUnreadWithoutWindowRules(t *testing.T) {
	skipInShortTier(t)
	cases, _ := navigationWindowRiskCases()
	data := cases["repeat-with-endings"]
	previous := validationSetWindowedStrategy(false)
	buffered := windowedReports(t, "repeat-with-endings", data)
	validationSetWindowedStrategy(true)
	previousRules := validationSetWindowRulesOff(true)
	windowed, reasons := navigationWindowReasons(t, "repeat-with-endings", data)
	validationSetWindowRulesOff(previousRules)
	validationSetWindowedStrategy(previous)
	for label, want := range buffered {
		if windowed[label] != want {
			t.Errorf("%s: windowed report differs from buffered", label)
		}
	}
	if len(reasons) != 1 || reasons[0] != "unbound" {
		t.Fatalf("the windows' work ended with %q, want unbound", reasons)
	}
}

// The risk cases select every family: the rows the provider publishes are
// the same with the windows' work as without it.
func TestWindowNavigationContextMatches(t *testing.T) {
	skipInShortTier(t)
	cases, _ := navigationWindowRiskCases()
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for name, data := range cases {
		run := func(off bool) string {
			defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
			defer validationSetWindowNavigationOff(validationSetWindowNavigationOff(off))
			r, err := InspectXML(context.Background(), bytes.NewReader(data), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: validation.ContextFamilyAll})
			encoded, _ := json.Marshal(r)
			return string(encoded) + fmt.Sprint(err)
		}
		on, off := run(false), run(true)
		if on != off {
			t.Errorf("%s: the report differs with the windows' work", name)
		}
		if !strings.Contains(on, `"navigation`) && name != "unbound-window" && !strings.HasPrefix(name, "truncated") {
			t.Errorf("%s: no navigation context published", name)
		}
	}
}

// Windows read a listening's statements but resolve no player: the context
// facts the provider charges are the same with the windows' work, without it
// and under the buffered strategy.
func TestWindowNavigationChargesNoContextFacts(t *testing.T) {
	skipInShortTier(t)
	cases, _ := navigationWindowRiskCases()
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for _, name := range []string{"listening", "listening-duplicate-targets", "instrument-change-in-repeat"} {
		facts := func(windowed, off bool) int64 {
			defer validationSetWindowedStrategy(validationSetWindowedStrategy(windowed))
			defer validationSetWindowNavigationOff(validationSetWindowNavigationOff(off))
			used := int64(-1)
			defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, a *validation.Account) {
				if stage == "finished" {
					used, _ = a.Usage(validation.BudgetContextFacts)
				}
			}))
			if _, err := InspectXML(context.Background(), bytes.NewReader(cases[name]), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: validation.ContextFamilyAll}); err != nil {
				t.Fatal(err)
			}
			return used
		}
		buffered, on, off := facts(false, false), facts(true, false), facts(true, true)
		if buffered <= 0 || on != buffered || off != buffered {
			t.Errorf("%s: context facts buffered %d, windowed %d, without the work %d", name, buffered, on, off)
		}
	}
}

// TestWindowNavigationDegradationOnCorpus measures how often the windows'
// work is not adopted on the official files and the MusicXML test suite.
func TestWindowNavigationDegradationOnCorpus(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	var files []string
	for _, dir := range []string{"testdata/official", "testdata/corpus"} {
		if err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && (strings.HasSuffix(path, ".xml") || strings.HasSuffix(path, ".musicxml")) {
				files = append(files, path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 34}
	defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
	var current string
	adopted := map[string]bool{}
	failed := map[string]map[string]bool{}
	windows := 0
	defer validationSetWindowNavigationObserver(validationSetWindowNavigationObserver(func(reason string, covered int) {
		if reason == "" {
			adopted[current] = true
			windows += covered
			return
		}
		if failed[reason] == nil {
			failed[reason] = map[string]bool{}
		}
		failed[reason][filepath.Base(current)] = true
	}))
	read := 0
	for i := 0; i < len(files); i += windowedStride() {
		current = files[i]
		data, err := os.ReadFile(current)
		if err != nil {
			t.Fatal(err)
		}
		read++
		_, _ = InspectXML(context.Background(), bytes.NewReader(data), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: validation.ContextFamilyAll})
	}
	if len(adopted) == 0 || windows == 0 {
		t.Fatalf("no navigation work adopted: %d documents read, others: %v", read, failed)
	}
	// The bound of the design is 5 % of the corpus; a sample of it gets a
	// margin of one document in forty.
	bound := 5
	if windowedStride() != 1 {
		bound = 10
	}
	if 100*(read-len(adopted)) > bound*read {
		t.Fatalf("%d of %d documents not adopted; reported: %v", read-len(adopted), read, failed)
	}
	t.Logf("%d documents: %d adopted over %d windows, others: %v", read, len(adopted), windows, failed)
}

// A note element the windows did not read drops the work, and the reports
// are the same; a count kept wrong, a walk without ancestors and a read of
// a window's node in Finish end the run with a contract error.
func TestWindowNavigationTampered(t *testing.T) {
	skipInShortTier(t)
	cases, _ := navigationWindowRiskCases()
	data := cases["instrument-change-in-repeat"]
	previous := validationSetWindowedStrategy(false)
	buffered := windowedReports(t, "instrument-change-in-repeat", data)
	validationSetWindowedStrategy(true)
	previousTamper := validationSetWindowNavigationTamper("note")
	windowed, reasons := navigationWindowReasons(t, "instrument-change-in-repeat", data)
	validationSetWindowNavigationTamper(previousTamper)
	validationSetWindowedStrategy(previous)
	for label, want := range buffered {
		if windowed[label] != want {
			t.Errorf("%s: windowed report differs from buffered", label)
		}
	}
	if !slices.Contains(reasons, "note") {
		t.Fatalf("the windows' work ended with %q, want note", reasons)
	}
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for _, c := range []struct{ name, tamper string }{{"plain", "retained"}, {"unbound-window", "retained"}, {"plain", "sealed"}, {"repeat-with-endings", "chain"}, {"instrument-change-in-repeat", "chain"}} {
		func() {
			defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
			defer validationSetWindowNavigationTamper(validationSetWindowNavigationTamper(c.tamper))
			r, err := InspectXML(context.Background(), bytes.NewReader(cases[c.name]), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: validation.ContextFamilyAll})
			if err == nil || r.AssessmentComplete || !strings.Contains(err.Error(), "window navigation") {
				t.Fatalf("%s, %s: complete=%v err=%v", c.name, c.tamper, r.AssessmentComplete, err)
			}
		}()
	}
}

// The windows' work ends with nothing charged: after Finish the account
// holds what it holds without the work, adopted or dropped, and the reports
// are the same.
func TestWindowNavigationReleasesItsCharge(t *testing.T) {
	skipInShortTier(t)
	cases, _ := navigationWindowRiskCases()
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for _, name := range []string{"plain", "listening", "instrument-change-in-repeat", "unbound-window"} {
		for _, families := range []validation.ContextFamilies{0, validation.ContextFamilyAll} {
			run := func(off bool) (used int64, report string) {
				defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
				defer validationSetWindowNavigationOff(validationSetWindowNavigationOff(off))
				defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, a *validation.Account) {
					if stage == "finished" {
						used, _ = a.Usage(validation.BudgetBufferedBytes)
					}
				}))
				r, err := InspectXML(context.Background(), bytes.NewReader(cases[name]), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: families})
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				return used, string(encoded)
			}
			offUsed, offReport := run(true)
			onUsed, onReport := run(false)
			if onReport != offReport {
				t.Fatalf("%s, context %b: the report differs with the windows' work", name, families)
			}
			slack := int64(0)
			if families != 0 {
				slack = finishHeapNoise
			}
			if onUsed-offUsed > slack || offUsed-onUsed > slack {
				t.Fatalf("%s, context %b: %d bytes charged after the work, %d without it", name, families, onUsed, offUsed)
			}
		}
	}
}

// What windows keep is charged at least its heap: on a part dense with
// listening, listen and sounds the work adds no more live heap before
// Finish than it charges, and nodes with nothing to keep cost a bit each.
func TestWindowNavigationChargeCoversTheHeap(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	dense := navigationWindowListenNote(true, `<listen><assess type="no" player="P1-p1"/><wait player="P1-p1"/><other-listen type="t">value</other-listen></listen>`)
	denseBar := `<listening><sync type="event" player="P1-p1"/><other-listening type="x">v</other-listening></listening>` + strings.Repeat(dense, 4) + `<sound tempo="90"><midi-instrument id="P1-I1"><midi-program>3</midi-program></midi-instrument></sound>` + navigationWindowBackward
	measure := func(data []byte, off bool) (charged, live int64) {
		defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
		defer validationSetWindowNavigationOff(validationSetWindowNavigationOff(off))
		defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, a *validation.Account) {
			if stage == "evaluating" {
				charged, _ = a.Usage(validation.BudgetBufferedBytes)
				live = liveHeap()
			}
		}))
		if _, err := InspectXML(context.Background(), bytes.NewReader(data), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big}); err != nil {
			t.Fatal(err)
		}
		return charged, live
	}
	parts := navigationWindowPart(300, nil)
	for i := range parts {
		parts[i] = denseBar
	}
	data := navigationWindowScore(parts)
	onCharged, onLive := measure(data, false)
	offCharged, offLive := measure(data, true)
	if onLive-offLive > onCharged-offCharged {
		t.Fatalf("the windows' work adds %d live bytes and charges %d", onLive-offLive, onCharged-offCharged)
	}
	// Nodes with nothing to keep: a bit each, and the state.
	short, _ := measure(navigationWindowScore(navigationWindowPart(20, nil)), false)
	shortOff, _ := measure(navigationWindowScore(navigationWindowPart(20, nil)), true)
	long, _ := measure(navigationWindowScore(navigationWindowPart(400, nil)), false)
	longOff, _ := measure(navigationWindowScore(navigationWindowPart(400, nil)), true)
	// One bit per node of the 380 more measures, in an array that at most
	// doubles.
	bar := navigationWindowBar("", "")
	nodes := int64(1 + strings.Count(bar, "<") - strings.Count(bar, "</"))
	if growth := (long - longOff) - (short - shortOff); growth < 0 || growth > 2*380*nodes/8+64 {
		t.Fatalf("the work charges %d more bytes for 400 plain measures than for 20", growth)
	}
}

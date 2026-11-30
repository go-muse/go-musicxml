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

// repeatsWindowNote is a quarter note of one voice and staff.
func repeatsWindowNote(step string, voice, staff int) string {
	return fmt.Sprintf(`<note><pitch><step>%s</step><octave>4</octave></pitch><duration>2</duration><voice>%d</voice><type>quarter</type><staff>%d</staff></note>`, step, voice, staff)
}

// repeatsWindowBar is a measure of four quarters on staff 1 in voice 1.
func repeatsWindowBar(steps string) string {
	var b strings.Builder
	for _, step := range steps {
		b.WriteString(repeatsWindowNote(string(step), 1, 1))
	}
	return b.String()
}

// repeatsWindowStyle is an attributes element with a measure style.
func repeatsWindowStyle(style string) string {
	return `<attributes><measure-style>` + style + `</measure-style></attributes>`
}

// repeatsWindowPart is a part of measures, the first carrying the
// attributes, with the given contents.
func repeatsWindowPart(id, attributes string, measures ...string) string {
	var b strings.Builder
	b.WriteString(`<part id="` + id + `">`)
	for i, m := range measures {
		fmt.Fprintf(&b, `<measure number="%d">`, i+1)
		if i == 0 {
			b.WriteString(attributes)
		}
		b.WriteString(m + `</measure>`)
	}
	b.WriteString(`</part>`)
	return b.String()
}

const repeatsWindowAttributes = `<attributes><divisions>2</divisions><key><fifths>0</fifths></key><time><beats>4</beats><beat-type>4</beat-type></time><staves>2</staves><clef number="1"><sign>G</sign><line>2</line></clef><clef number="2"><sign>F</sign><line>4</line></clef></attributes>`

// repeatsWindowScore is a partwise score of the given parts.
func repeatsWindowScore(parts ...string) []byte {
	var list, body strings.Builder
	for i, part := range parts {
		fmt.Fprintf(&list, `<score-part id="P%d"><part-name>P%d</part-name></score-part>`, i+1, i+1)
		body.WriteString(part)
	}
	return []byte(`<score-partwise version="4.0"><part-list>` + list.String() + `</part-list>` + body.String() + `</score-partwise>`)
}

// repeatsWindowMeasures is a part P<n> of plain measures, with the measures
// named by index replaced.
func repeatsWindowMeasures(part, count int, replace map[int]string) string {
	measures := make([]string, count)
	for i := range measures {
		measures[i] = repeatsWindowBar("CDEF")
		if m, ok := replace[i]; ok {
			measures[i] = m
		}
	}
	return repeatsWindowPart(fmt.Sprintf("P%d", part), repeatsWindowAttributes, measures...)
}

func repeatsWindowMeasureRepeat(size int) string {
	return repeatsWindowStyle(fmt.Sprintf(`<measure-repeat type="start" slashes="1">%d</measure-repeat>`, size))
}

var repeatsWindowMeasureStop = repeatsWindowStyle(`<measure-repeat type="stop"/>`)

// repeatsWindowRiskCases are documents whose repeats a later measure or part
// decides, with the end each must give the windows' search.
func repeatsWindowRiskCases() (map[string][]byte, map[string]string) {
	bar := repeatsWindowBar("CDEF")
	cases := map[string][]byte{
		"no-repeats":           repeatsWindowScore(repeatsWindowMeasures(1, 6, nil)),
		"no-repeats-two-parts": repeatsWindowScore(repeatsWindowMeasures(1, 6, nil), repeatsWindowMeasures(2, 3, nil)),
		"barline-repeats-only": repeatsWindowScore(repeatsWindowMeasures(1, 4, map[int]string{
			0: `<barline location="left"><bar-style>heavy-light</bar-style><repeat direction="forward"/></barline>` + bar,
			2: bar + `<barline location="right"><bar-style>light-heavy</bar-style><ending number="1" type="stop"/><repeat direction="backward" times="2"/></barline>`,
		})),
		"measure-repeat-1": repeatsWindowScore(repeatsWindowMeasures(1, 5, map[int]string{1: repeatsWindowMeasureRepeat(1) + bar, 3: repeatsWindowMeasureStop + bar})),
		"measure-repeat-2": repeatsWindowScore(repeatsWindowMeasures(1, 7, map[int]string{2: repeatsWindowMeasureRepeat(2) + bar, 5: repeatsWindowMeasureStop + bar})),
		"measure-repeat-4": repeatsWindowScore(repeatsWindowMeasures(1, 10, map[int]string{4: repeatsWindowMeasureRepeat(4) + bar, 8: repeatsWindowMeasureStop + bar})),
		// The repeated measures differ from their pattern only in the last
		// measure of the pattern.
		"pattern-differs-last": repeatsWindowScore(repeatsWindowMeasures(1, 6, map[int]string{1: repeatsWindowBar("CDEG"), 2: repeatsWindowMeasureRepeat(2) + bar, 3: repeatsWindowBar("CDEF"), 4: repeatsWindowMeasureStop + bar})),
		// The window's last node is its only repeat.
		"stop-last-in-window": repeatsWindowScore(repeatsWindowMeasures(1, 5, map[int]string{2: repeatsWindowMeasureStop})),
		"start-without-stop":  repeatsWindowScore(repeatsWindowMeasures(1, 5, map[int]string{2: repeatsWindowMeasureRepeat(1) + bar})),
		"stop-without-start":  repeatsWindowScore(repeatsWindowMeasures(1, 5, map[int]string{2: repeatsWindowMeasureStop + bar})),
		"beat-repeat-voices": repeatsWindowScore(repeatsWindowMeasures(1, 4, map[int]string{1: repeatsWindowStyle(`<beat-repeat type="start" slashes="1"><slash-type>quarter</slash-type><except-voice>2</except-voice></beat-repeat>`) +
			repeatsWindowNote("C", 1, 1) + repeatsWindowNote("C", 1, 1) + `<backup><duration>4</duration></backup>` + repeatsWindowNote("E", 2, 2) + repeatsWindowNote("E", 2, 2) +
			repeatsWindowStyle(`<beat-repeat type="stop"/>`)})),
		"slash-staves": repeatsWindowScore(repeatsWindowMeasures(1, 4, map[int]string{1: `<attributes><measure-style number="2"><slash type="start" use-stems="yes"><slash-type>quarter</slash-type></slash></measure-style></attributes>` + bar,
			3: `<attributes><measure-style number="2"><slash type="stop"/></measure-style></attributes>` + bar})),
		// A transposition in the last measure of the part concerns the
		// part-wide proof of a repeat at its start.
		"transpose-at-end": repeatsWindowScore(repeatsWindowMeasures(1, 5, map[int]string{1: repeatsWindowMeasureRepeat(1) + bar, 2: repeatsWindowMeasureStop + bar,
			4: `<attributes><transpose><diatonic>-1</diatonic><chromatic>-2</chromatic></transpose></attributes>` + bar})),
		"midi-in-part": repeatsWindowScore(repeatsWindowMeasures(1, 4, map[int]string{1: repeatsWindowMeasureRepeat(1) + bar, 2: repeatsWindowMeasureStop + bar,
			3: `<sound><midi-instrument id="P1-I1"><midi-program>2</midi-program></midi-instrument></sound>` + bar})),
		// A repeat in the second part, shorter than the first.
		"repeat-in-second-part": repeatsWindowScore(repeatsWindowMeasures(1, 6, nil), repeatsWindowMeasures(2, 3, map[int]string{1: repeatsWindowMeasureRepeat(1) + bar})),
		// A window whose binding proves a failure is not searched.
		"unbound-window": repeatsWindowScore(repeatsWindowMeasures(1, 4, map[int]string{2: bar + `<unexpected/>`})),
		"timewise-no-repeats": []byte(`<score-timewise version="4.0"><part-list><score-part id="P1"><part-name>A</part-name></score-part></part-list>` +
			`<measure number="1"><part id="P1">` + repeatsWindowAttributes + bar + `</part></measure><measure number="2"><part id="P1">` + bar + `</part></measure></score-timewise>`),
		"timewise-repeat": []byte(`<score-timewise version="4.0"><part-list><score-part id="P1"><part-name>A</part-name></score-part></part-list>` +
			`<measure number="1"><part id="P1">` + repeatsWindowAttributes + bar + `</part></measure><measure number="2"><part id="P1">` + repeatsWindowMeasureRepeat(1) + bar + `</part></measure><measure number="3"><part id="P1">` + repeatsWindowMeasureStop + bar + `</part></measure></score-timewise>`),
	}
	// Input ending inside an open repeat range.
	whole := repeatsWindowScore(repeatsWindowMeasures(1, 5, map[int]string{1: repeatsWindowMeasureRepeat(1) + bar, 3: repeatsWindowMeasureStop + bar}))
	cases["truncated-in-range"] = whole[:bytes.Index(whole, []byte(`<measure number="3">`))+40]
	plain := repeatsWindowScore(repeatsWindowMeasures(1, 5, nil))
	cases["truncated-no-repeats"] = plain[:bytes.Index(plain, []byte(`<measure number="3">`))+40]
	expected := map[string]string{
		"no-repeats":            "",
		"no-repeats-two-parts":  "",
		"barline-repeats-only":  "",
		"measure-repeat-1":      "present",
		"measure-repeat-2":      "present",
		"measure-repeat-4":      "present",
		"pattern-differs-last":  "present",
		"start-without-stop":    "present",
		"stop-last-in-window":   "present",
		"stop-without-start":    "present",
		"beat-repeat-voices":    "present",
		"slash-staves":          "present",
		"transpose-at-end":      "present",
		"midi-in-part":          "present",
		"repeat-in-second-part": "present",
		"unbound-window":        "unbound",
		"timewise-no-repeats":   "",
		"timewise-repeat":       "present",
		"truncated-in-range":    "present",
		"truncated-no-repeats":  "unsettled",
	}
	return cases, expected
}

// TestWindowRepeatsRiskCases compares the two strategies on documents whose
// repeats a later measure or part decides, and on documents whose windows
// cannot be adopted; each ends the windows' search as expected.
func TestWindowRepeatsRiskCases(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	cases, expected := repeatsWindowRiskCases()
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			previous := validationSetWindowedStrategy(false)
			buffered := windowedReports(t, name, data)
			validationSetWindowedStrategy(true)
			var reasons []string
			previousObserver := validationSetWindowRepeatsObserver(func(reason string, _ int) {
				if !slices.Contains(reasons, reason) {
					reasons = append(reasons, reason)
				}
			})
			windowed := windowedReports(t, name, data)
			validationSetWindowRepeatsObserver(previousObserver)
			validationSetWindowedStrategy(previous)
			for label, want := range buffered {
				if windowed[label] != want {
					t.Errorf("%s: windowed report differs from buffered", label)
				}
			}
			want := expected[name]
			if !slices.Contains(reasons, want) {
				t.Fatalf("the windows' search ended with %q, want %q", reasons, want)
			}
			for _, reason := range reasons {
				// Truncated input ends some entry points before Finish
				// evaluates the provider; a model holds no element the
				// source does not declare, so its windows bind.
				if reason != want && reason != "unsettled" && !(want == "unbound" && reason == "") {
					t.Fatalf("the windows' search ended with %q, want %q", reasons, want)
				}
			}
		})
	}
}

// A window whose rules are not evaluated is not searched either: the search
// ends there, and the reports are the same.
func TestWindowRepeatsUnreadWithoutWindowRules(t *testing.T) {
	skipInShortTier(t)
	cases, _ := repeatsWindowRiskCases()
	data := cases["no-repeats"]
	previous := validationSetWindowedStrategy(false)
	buffered := windowedReports(t, "no-repeats", data)
	validationSetWindowedStrategy(true)
	var reasons []string
	previousObserver := validationSetWindowRepeatsObserver(func(reason string, _ int) {
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	})
	previousRules := validationSetWindowRulesOff(true)
	windowed := windowedReports(t, "no-repeats", data)
	validationSetWindowRulesOff(previousRules)
	validationSetWindowRepeatsObserver(previousObserver)
	validationSetWindowedStrategy(previous)
	for label, want := range buffered {
		if windowed[label] != want {
			t.Errorf("%s: windowed report differs from buffered", label)
		}
	}
	if len(reasons) != 1 || reasons[0] != "unbound" {
		t.Fatalf("the windows' search ended with %q, want unbound", reasons)
	}
}

// TestWindowRepeatsDegradationOnCorpus measures how often the windows'
// search is not adopted on the official files and the MusicXML test suite.
func TestWindowRepeatsDegradationOnCorpus(t *testing.T) {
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
	defer validationSetWindowRepeatsObserver(validationSetWindowRepeatsObserver(func(reason string, covered int) {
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
		t.Fatalf("no repeat search adopted: %d documents read, others: %v", read, failed)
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

// A repeat left outside every window is found by Finish, which then reads
// the whole document; a count the search keeps wrong ends the run with a
// contract error.
func TestWindowRepeatsTampered(t *testing.T) {
	skipInShortTier(t)
	cases, _ := repeatsWindowRiskCases()
	data := cases["measure-repeat-2"]
	previous := validationSetWindowedStrategy(false)
	buffered := windowedReports(t, "measure-repeat-2", data)
	validationSetWindowedStrategy(true)
	var reasons []string
	previousObserver := validationSetWindowRepeatsObserver(func(reason string, _ int) {
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	})
	previousTamper := validationSetWindowRepeatsTamper("outside")
	windowed := windowedReports(t, "measure-repeat-2", data)
	validationSetWindowRepeatsTamper(previousTamper)
	validationSetWindowRepeatsObserver(previousObserver)
	validationSetWindowedStrategy(previous)
	for label, want := range buffered {
		if windowed[label] != want {
			t.Errorf("%s: windowed report differs from buffered", label)
		}
	}
	if !slices.Contains(reasons, "outside") {
		t.Fatalf("the windows' search ended with %q, want outside", reasons)
	}

	// Releasing more than was retained, adopted or dropped, and reading a
	// searched window's node in Finish.
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for _, c := range []struct{ name, tamper string }{{"no-repeats", "retained"}, {"measure-repeat-1", "retained"}, {"no-repeats", "sealed"}} {
		func() {
			defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
			defer validationSetWindowRepeatsTamper(validationSetWindowRepeatsTamper(c.tamper))
			r, err := InspectXML(context.Background(), bytes.NewReader(cases[c.name]), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: validation.ContextFamilyAll})
			if err == nil || r.AssessmentComplete || !strings.Contains(err.Error(), "window repeats") {
				t.Fatalf("%s, %s: complete=%v err=%v", c.name, c.tamper, r.AssessmentComplete, err)
			}
		}()
	}
}

// Windows without a repeat leave nothing behind: what the search charges
// on top of the session's charge before Finish is the same for a part of 20
// measures and of 400, and so is the live heap it adds.
func TestWindowRepeatsKeepNothingPerWindow(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	measure := func(count int, off bool) (charged int64) {
		defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
		defer validationSetWindowRepeatsOff(validationSetWindowRepeatsOff(off))
		defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, a *validation.Account) {
			if stage == "evaluating" {
				charged, _ = a.Usage(validation.BudgetBufferedBytes)
			}
		}))
		data := repeatsWindowScore(repeatsWindowMeasures(1, count, nil), repeatsWindowMeasures(2, count/2, nil))
		if _, err := InspectXML(context.Background(), bytes.NewReader(data), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big}); err != nil {
			t.Fatal(err)
		}
		return charged
	}
	short := measure(20, false) - measure(20, true)
	long := measure(400, false) - measure(400, true)
	if short != long || short <= 0 {
		t.Fatalf("the search charges %d bytes before Finish for 20 measures, %d for 400", short, long)
	}
	heap := func(count int, off bool) int64 {
		defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
		defer validationSetWindowRepeatsOff(validationSetWindowRepeatsOff(off))
		var live int64
		defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, _ *validation.Account) {
			if stage == "evaluating" {
				live = liveHeap()
			}
		}))
		data := repeatsWindowScore(repeatsWindowMeasures(1, count, nil), repeatsWindowMeasures(2, count/2, nil))
		if _, err := InspectXML(context.Background(), bytes.NewReader(data), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big}); err != nil {
			t.Fatal(err)
		}
		return live
	}
	// The heap is noisier than the charge; the search's own state is a
	// few hundred bytes whatever the length.
	growth := (heap(400, false) - heap(400, true)) - (heap(20, false) - heap(20, true))
	if growth > 64<<10 || growth < -64<<10 {
		t.Fatalf("the search's live heap grows by %d bytes from 20 to 400 measures", growth)
	}
}

// The windows' search ends with nothing charged: after Finish the account
// holds what it holds without the search, adopted or dropped, and the
// reports are the same.
func TestWindowRepeatsReleaseTheirCharge(t *testing.T) {
	skipInShortTier(t)
	cases, _ := repeatsWindowRiskCases()
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for _, name := range []string{"no-repeats", "measure-repeat-2", "unbound-window"} {
		for _, families := range []validation.ContextFamilies{0, validation.ContextFamilyAll} {
			run := func(off bool) (used int64, report string) {
				defer validationSetWindowedStrategy(validationSetWindowedStrategy(true))
				defer validationSetWindowRepeatsOff(validationSetWindowRepeatsOff(off))
				defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, a *validation.Account) {
					if stage == "finished" {
						used, _ = a.Usage(validation.BudgetBufferedBytes)
					}
				}))
				r, err := InspectXML(context.Background(), bytes.NewReader(cases[name]), SourceOptions{Profile: ProfileSourceContext, Budgets: big, Context: families})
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
				t.Fatalf("%s, context %b: the report differs with the windows' search", name, families)
			}
			slack := int64(0)
			if families != 0 {
				slack = finishHeapNoise
			}
			if onUsed-offUsed > slack || offUsed-onUsed > slack {
				t.Fatalf("%s, context %b: %d bytes charged after the search, %d without it", name, families, onUsed, offUsed)
			}
		}
	}
}

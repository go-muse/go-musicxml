package musicxml

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/go-muse/go-musicxml/validation"
)

// windowedModelHoles calls visit with the path of every choice record of
// document v (an element of a slice of a generated *Content struct) and a
// function that appends an empty record, which no element can represent, to
// that slice.
func windowedModelHoles(v reflect.Value, path string, visit func(path string, hole func())) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			windowedModelHoles(v.Elem(), path, visit)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				windowedModelHoles(v.Field(i), path+"."+v.Type().Field(i).Name, visit)
			}
		}
	case reflect.Slice:
		if element := v.Type().Elem(); element.Kind() == reflect.Struct && strings.HasSuffix(element.Name(), "Content") && v.Len() > 0 {
			slice := v
			visit(path, func() { slice.Set(reflect.Append(slice, reflect.Zero(element))) })
		}
		for i := 0; i < v.Len(); i++ {
			windowedModelHoles(v.Index(i), fmt.Sprintf("%s[%d]", path, i), visit)
		}
	}
}

// An empty choice record in a model has no element: the model's
// representation fails there, and the schema binding cannot reach the
// record's siblings' declarations. Under the buffered strategy the siblings'
// rules read the binding's verdict, blocked by that failure. A window whose
// binding leaves such a node without schema state evaluates its rules in
// Finish, after the document is bound, so both strategies report alike. One
// hole at a time, at every choice record of two documents, under every model
// profile with and without the complete projection.
func TestWindowedStrategyMatchesBufferedOnModelHoles(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	base := map[string]string{"CREDITS": "", "ROOTATTR": "", "PART1ATTR": "", "M2ID": "m2", "DIV2": "1", "DUR2": "4", "MIDDLE": "", "TRAILING": "", "PART2ID": "P2", "NOTEID": "o1", "ROOTTRAILING": ""}
	risk := windowedRiskScore
	for key, value := range base {
		risk = strings.ReplaceAll(risk, key, value)
	}
	// In "one slur" the only node binding cannot reach is the slur, the last
	// node of its measure.
	documents := map[string][]byte{"risk score": []byte(risk), "span marks": spansWindowHeavy(4), "one slur": []byte(`<score-partwise version="4.0"><part-list><score-part id="P1"><part-name>A</part-name></score-part></part-list><part id="P1"><measure number="1"><attributes><divisions>1</divisions></attributes><note><pitch><step>C</step><octave>4</octave></pitch><duration>1</duration><notations><slur type="start"/></notations></note></measure></part></score-partwise>`)}
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 34}
	profiles := []ModelProfile{ProfileModelXSD, ProfileModelLocal, ProfileModelSemantics, ProfileModelContext}
	inside := 0
	for name, data := range documents {
		decode := func() Document {
			document, err := Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return document
		}
		var paths []string
		windowedModelHoles(reflect.ValueOf(decode()), "", func(path string, _ func()) { paths = append(paths, path) })
		if len(paths) < 2 {
			t.Fatalf("%s: %d choice records", name, len(paths))
		}
		for position, path := range paths {
			if strings.Contains(path, ".Measure[") {
				inside++
			}
			report := func(windowed bool, profile ModelProfile, families validation.ContextFamilies) string {
				defer validationSetWindowedStrategy(validationSetWindowedStrategy(windowed))
				document := decode()
				seen := 0
				windowedModelHoles(reflect.ValueOf(document), "", func(_ string, hole func()) {
					if seen == position {
						hole()
					}
					seen++
				})
				r, err := AssessModel(context.Background(), document, ModelOptions{Profile: profile, Budgets: big, Context: families})
				encoded, marshalErr := json.Marshal(r)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				return string(encoded) + fmt.Sprintf(" error=%v", err)
			}
			for _, profile := range profiles {
				for _, families := range []validation.ContextFamilies{0, validation.ContextFamilyAll} {
					if want, got := report(false, profile, families), report(true, profile, families); got != want {
						t.Errorf("%s, hole after %s, %s, context=%b: windowed report differs from buffered at %s", name, path, profile, families, windowedDifference(want, got))
					}
				}
			}
		}
	}
	if inside < 50 {
		t.Fatalf("%d holes inside measures", inside)
	}
}

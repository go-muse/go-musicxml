package musicxml

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-muse/go-musicxml/validation"
)

// Identical runs charge identical buffered bytes, under both strategies and
// every selection of the context projection: a run close to MaxBufferedBytes
// must not complete or stop by chance. The windowed timeline's compact store
// interned the first of equal numbers a pack met, in map order, and every
// projected copy of it was charged for its spare limb capacity; the charge
// varied by up to 66 KB between runs with the timing, spans, navigation or
// complete projection. By default three runs of each case on dense span
// marks and MozaChloSample, with no projection, the complete one and the
// three that varied; with MUSICXML_WINDOWED_FULL=1 a hundred runs, every
// family alone, and MozartTrio too.
func TestBufferedChargeIsTheSameOnIdenticalRuns(t *testing.T) {
	skipInShortTier(t)
	if raceEnabled {
		t.Skip("slow under the race detector")
	}
	full := os.Getenv("MUSICXML_WINDOWED_FULL") != ""
	runs, names := 3, []string{"MozaChloSample.musicxml"}
	selections := []validation.ContextFamilies{0, validation.ContextFamilyAll, validation.ContextFamilyTiming, validation.ContextFamilySpans, validation.ContextFamilyNavigation}
	if full {
		runs, names, selections = 100, append(names, "MozartTrio.musicxml"), selections[:2]
		for family := validation.ContextFamilyTiming; family <= validation.ContextFamilyDictionaries; family <<= 1 {
			selections = append(selections, family)
		}
	}
	documents := map[string][]byte{"span marks": spansWindowHeavy(40)}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join("testdata", "official", name))
		if err != nil {
			t.Fatal(err)
		}
		documents[name] = data
	}
	big := validation.Budgets{MaxRuleSteps: 1 << 40, MaxBufferedBytes: 1 << 40}
	for name, data := range documents {
		for _, windowed := range []bool{false, true} {
			for _, families := range selections {
				label := fmt.Sprintf("%s, windowed=%v, context=%b", name, windowed, families)
				charges := map[int64]int{}
				func() {
					defer validationSetWindowedStrategy(validationSetWindowedStrategy(windowed))
					var charge int64
					defer validationSetFinishObserver(validationSetFinishObserver(func(stage string, account *validation.Account) {
						if stage == "finished" {
							charge, _ = account.Usage(validation.BudgetBufferedBytes)
						}
					}))
					for i := 0; i < runs; i++ {
						charge = -1
						if _, err := InspectXML(context.Background(), bytes.NewReader(data), SourceOptions{Profile: ProfileSourceSemantics, Budgets: big, Context: families}); err != nil {
							t.Fatalf("%s: %v", label, err)
						}
						if charge < 0 {
							t.Fatalf("%s: Finish did not finish", label)
						}
						charges[charge]++
					}
				}()
				if len(charges) != 1 {
					t.Errorf("%s: %d identical runs charged %v", label, runs, charges)
				}
			}
		}
	}
}

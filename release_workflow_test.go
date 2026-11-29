package musicxml

import (
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// releaseOperatingSystems are the runners of every verification job of the
// release. Linux is pinned: the external oracles are calibrated against the
// libxml2 that ubuntu-24.04 ships.
var releaseOperatingSystems = []string{"ubuntu-24.04", "macos-latest", "windows-latest"}

func releaseJobs(t *testing.T, raw string) map[string]string {
	t.Helper()
	return raceCIJobsFromText(t, raw)
}

// releaseStageCommands are the check-script stages each verification job
// runs, with the values its shard variable takes.
var releaseStageCommands = map[string]struct {
	command, variable string
	shards            []string
}{
	"quality": {"bash scripts/check-all.sh mod generate format vet", "", nil},
	"test":    {"bash scripts/check-all.sh test", "TEST_SHARD", []string{"1", "2"}},
	"race":    {"bash scripts/check-all.sh race", "RACE_SHARD", []string{"root-1", "root-2", "root-3", "root-4", "packages"}},
	"fuzz":    {"bash scripts/check-all.sh fuzz", "", nil},
}

// releaseWorkflowProblems lists what keeps a release workflow from running
// every stage of the check script on every platform before it publishes.
func releaseWorkflowProblems(t *testing.T, raw string) []string {
	t.Helper()
	var problems []string
	jobs := releaseJobs(t, raw)
	var ids []string
	for id := range jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if want := []string{"fuzz", "publish", "quality", "race", "test", "verify-tag"}; !reflect.DeepEqual(ids, want) {
		problems = append(problems, "jobs "+strings.Join(ids, ","))
	}
	stages := map[string]bool{}
	for id, want := range releaseStageCommands {
		job := jobs[id]
		if !strings.Contains(job, "\n    runs-on: ${{ matrix.os }}\n    timeout-minutes: 25\n") {
			problems = append(problems, id+": runner or time limit")
		}
		if !strings.Contains(job, "\n        os:\n          - "+strings.Join(releaseOperatingSystems, "\n          - ")+"\n") {
			problems = append(problems, id+": platforms")
		}
		if strings.Contains(job, "continue-on-error") || strings.Contains(job, "\n    if:") {
			problems = append(problems, id+": may not fail the release")
		}
		if strings.Count(job, "run: ") != 1 && !strings.Contains(job, "Install xmllint") {
			problems = append(problems, id+": runs more than its stage")
		}
		if !strings.Contains(job, "\n"+strings.Repeat(" ", 10)+want.command+"\n") && !strings.Contains(job, "run: "+want.command+"\n") {
			problems = append(problems, id+": command")
		}
		if want.variable != "" {
			if !strings.Contains(job, "\n        shard: ["+strings.Join(want.shards, ", ")+"]\n") || !strings.Contains(job, "\n          "+want.variable+": ${{ matrix.shard }}\n") {
				problems = append(problems, id+": shards")
			}
		}
		for _, stage := range strings.Fields(strings.TrimPrefix(want.command, "bash scripts/check-all.sh")) {
			stages[stage] = true
		}
	}
	script, err := os.ReadFile("scripts/check-all.sh")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^all_stages=\(([^)]*)\)$`).FindSubmatch(script)
	if match == nil {
		t.Fatal("check script declares no stages")
	}
	for _, stage := range strings.Fields(string(match[1])) {
		if !stages[stage] {
			problems = append(problems, "stage "+stage+" never runs")
		}
	}
	if !strings.Contains(jobs["publish"], "\n    needs: [verify-tag, quality, test, race, fuzz]\n") || strings.Contains(jobs["publish"], "always()") {
		problems = append(problems, "publish does not wait for every check")
	}
	if !strings.Contains(jobs["test"], "export MUSICXML_REQUIRE_XMLLINT=1") || !strings.Contains(jobs["test"], "libxml2-utils") {
		problems = append(problems, "test: external oracles not required on Linux")
	}
	for id, job := range jobs {
		if id != "publish" && strings.Contains(job, "ubuntu-latest") {
			problems = append(problems, id+": unpinned Linux runner")
		}
	}
	return problems
}

// The release runs every stage of scripts/check-all.sh on Linux, macOS and
// Windows, split into jobs that fit their limits, and publishes only when all
// of them succeed.
func TestReleaseWorkflowRunsEveryStageOnEveryPlatform(t *testing.T) {
	raw, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	if problems := releaseWorkflowProblems(t, string(raw)); len(problems) != 0 {
		t.Fatalf("release workflow: %q", problems)
	}
	// Each guarded property fails the guard when it is broken.
	lf := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, tc := range []struct{ name, from, to string }{
		{"a stage dropped", "bash scripts/check-all.sh mod generate format vet", "bash scripts/check-all.sh mod generate format"},
		{"one test shard", "        shard: [1, 2]\n", "        shard: [1]\n"},
		{"one race part", "        shard: [root-1, root-2, root-3, root-4, packages]\n", "        shard: [root-1, root-2, root-3, packages]\n"},
		{"a platform dropped", "          - windows-latest\n\n    steps:\n      - name: Check out repository\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n\n      - name: Set up Go", "\n    steps:\n      - name: Check out repository\n        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n\n      - name: Set up Go"},
		{"unpinned Linux", "    runs-on: ubuntu-24.04\n", "    runs-on: ubuntu-latest\n"},
		{"publish not waiting", "    needs: [verify-tag, quality, test, race, fuzz]\n", "    needs: [verify-tag, quality, test]\n"},
		{"a raised limit", "    runs-on: ${{ matrix.os }}\n    timeout-minutes: 25\n", "    runs-on: ${{ matrix.os }}\n    timeout-minutes: 60\n"},
		{"oracles optional", "export MUSICXML_REQUIRE_XMLLINT=1", "export MUSICXML_OPTIONAL=1"},
	} {
		if !strings.Contains(lf, tc.from) {
			t.Fatalf("%s: fixture text not found", tc.name)
		}
		if problems := releaseWorkflowProblems(t, strings.Replace(lf, tc.from, tc.to, 1)); len(problems) == 0 {
			t.Errorf("%s passes the guard", tc.name)
		}
	}
}

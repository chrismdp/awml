package awml

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"reflect"
	goruntime "runtime"
	"strings"
	"testing"
)

// diffOf compares two files of the family's dinners, named old.yaml and new.yaml.
func diffOf(t *testing.T, old, new string) Diff {
	t.Helper()
	diff, err := DiffSources(Source{File: "old.yaml", Text: []byte(old)}, Source{File: "new.yaml", Text: []byte(new)})
	if err != nil {
		t.Fatal(err)
	}
	return diff
}

// edited gives a file with each pair of old and new text replaced once, failing where one isn't there.
func edited(t *testing.T, source string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(source, pairs[i]) {
			t.Fatalf("%q isn't in the file", pairs[i])
		}
		source = strings.Replace(source, pairs[i], pairs[i+1], 1)
	}
	return source
}

// withoutFile is a diff without its file's unified diff, to compare what it found in the graphs.
func withoutFile(diff Diff) Diff {
	diff.File = ""
	return diff
}

func TestDiffFindsAPartAddedOneRelabelledAndOneRemovedAndNothingElse(t *testing.T) {
	new := edited(t, good,
		`  - { id: screen, kind: surface, label: Kitchen screen, in: family }`+"\n",
		`  - { id: shop, kind: ai, label: "Write the shopping list", in: family }`+"\n",
		`label: "Plan next week's dinners"`, `label: "Plan the week's dinners"`,
		`  - { from: mealplan, to: screen, kind: data }`+"\n",
		`  - { from: mealplan, to: shop, kind: data }`+"\n")
	got := withoutFile(diffOf(t, good, new))
	want := Diff{
		Parts: PartsDiff{
			Added: []GraphPart{{ID: "shop", Kind: "ai", Label: "Write the shopping list", In: "family", Decider: "ai"}},
			Removed: []RemovedPart{{
				GraphPart: GraphPart{ID: "screen", Kind: "surface", Label: "Kitchen screen", In: "family"},
				Lines:     []GraphLine{{From: "mealplan", To: "screen", Kind: "data", Points: "to"}},
			}},
			Changed: []ChangedItem{{ID: "plan", Fields: []FieldChange{{Field: "label", From: "Plan next week's dinners", To: "Plan the week's dinners"}}}},
		},
		Scopes: ItemsDiff[GraphGroup]{Added: []GraphGroup{}, Removed: []GraphGroup{}, Changed: []ChangedItem{}},
		Notes:  ItemsDiff[GraphComment]{Added: []GraphComment{}, Removed: []GraphComment{}, Changed: []ChangedItem{}},
		Lines: LinesDiff{
			Added:   []GraphLine{{From: "mealplan", To: "shop", Kind: "data", Points: "to"}},
			Removed: []GraphLine{{From: "mealplan", To: "screen", Kind: "data", Points: "to"}},
			Changed: []ChangedLine{},
		},
		Errors: ErrorsDiff{New: []GraphLine{}, Fixed: []GraphLine{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("diff gave\n%+v\nwant\n%+v", got, want)
	}
}

func TestDiffMatchesALineByItsEndsAndKind(t *testing.T) {
	relabelled := edited(t, good, `{ from: plan, to: mealplan, kind: data, label: posted }`, `{ from: plan, to: mealplan, kind: data, label: saved }`)
	lines := diffOf(t, good, relabelled).Lines
	want := LinesDiff{Added: []GraphLine{}, Removed: []GraphLine{}, Changed: []ChangedLine{{From: "plan", To: "mealplan", Kind: "data",
		Fields: []FieldChange{{Field: "label", From: "posted", To: "saved"}}}}}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("a relabelled line gave %+v", lines)
	}

	moved := edited(t, good, `{ from: mealplan, to: screen, kind: data }`, `{ from: plan, to: screen, kind: data }`)
	lines = diffOf(t, good, moved).Lines
	want = LinesDiff{
		Added:   []GraphLine{{From: "plan", To: "screen", Kind: "data", Points: "to"}},
		Removed: []GraphLine{{From: "mealplan", To: "screen", Kind: "data", Points: "to"}},
		Changed: []ChangedLine{},
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("a line whose end moved gave %+v", lines)
	}
}

func TestDiffFindsANewErrorAndAFixedOne(t *testing.T) {
	red := edited(t, good,
		`  - { id: note, kind: comment`, `  - { id: send, kind: outside, label: "Send the plan: Ask", in: family }`+"\n"+`  - { id: note, kind: comment`,
		`  - { from: note, to: plan, kind: tie }`, `  - { from: plan, to: send, kind: data }`+"\n"+`  - { from: note, to: plan, kind: tie }`)
	errors := diffOf(t, good, red).Errors
	if len(errors.New) != 1 || errors.New[0].From != "plan" || errors.New[0].To != "send" || len(errors.New[0].Breaks) == 0 || len(errors.Fixed) != 0 {
		t.Errorf("a new red line gave %+v", errors)
	}
	errors = diffOf(t, red, good).Errors
	if len(errors.Fixed) != 1 || errors.Fixed[0].From != "plan" || errors.Fixed[0].To != "send" || len(errors.New) != 0 {
		t.Errorf("a red line that went gave %+v", errors)
	}
	if errors := diffOf(t, red, red).Errors; len(errors.New) != 0 || len(errors.Fixed) != 0 {
		t.Errorf("a red line in both gave %+v", errors)
	}
}

func TestDiffFindsChangedScopesAndNotes(t *testing.T) {
	new := edited(t, good,
		`{ id: carers, label: carers }`, `{ id: carers, label: the carers }`,
		`{ id: note, kind: comment, label: "For example: scored" }`, `{ id: note, kind: comment, label: "For example: scored by hand" }`)
	diff := diffOf(t, good, new)
	if want := []ChangedItem{{ID: "carers", Fields: []FieldChange{{Field: "label", From: "carers", To: "the carers"}}}}; !reflect.DeepEqual(diff.Scopes.Changed, want) {
		t.Errorf("scopes changed: %+v", diff.Scopes.Changed)
	}
	if want := []ChangedItem{{ID: "note", Fields: []FieldChange{{Field: "label", From: "For example: scored", To: "For example: scored by hand"}}}}; !reflect.DeepEqual(diff.Notes.Changed, want) {
		t.Errorf("notes changed: %+v", diff.Notes.Changed)
	}
}

func TestDiffGivesEachFieldThatChangedOldAndNew(t *testing.T) {
	new := edited(t, good, `{ id: thu, kind: trigger, label: "Thursday 19:00" }`, `{ id: thu, kind: trigger, label: "Thursday 19:00", untrusted: true, description: "From the calendar" }`)
	changed := diffOf(t, good, new).Parts.Changed
	if len(changed) != 1 || changed[0].ID != "thu" {
		t.Fatalf("changed: %+v", changed)
	}
	fields := map[string]FieldChange{}
	for _, f := range changed[0].Fields {
		fields[f.Field] = f
	}
	if f := fields["untrusted"]; f.From != false || f.To != true {
		t.Errorf("untrusted changed as %+v", f)
	}
	if f := fields["description"]; f.From != "" || f.To != "From the calendar" {
		t.Errorf("description changed as %+v", f)
	}
}

func TestDiffOfFilesThatDifferOnlyInLayoutOrOrderIsEmpty(t *testing.T) {
	reordered := currentAwml + `
title: The family's dinners
scopes:
  - { id: carers, label: carers }
  - { id: family, label: family, in: carers }
parts:
  - { id: note, kind: comment, label: "For example: scored" }
  - { id: screen, kind: surface, label: Kitchen screen, in: family }
  - { id: mealplan, kind: context, label: Meal plan, in: family }
  - { id: plan, kind: ai, label: "Plan next week's dinners", in: family }
  - { id: thu, kind: trigger, label: "Thursday 19:00" }
lines:
  - { from: note, to: plan, kind: tie }
  - { from: mealplan, to: screen, kind: data }
  - { from: thu, to: plan, kind: start }
  - { from: plan, to: mealplan, kind: data, label: posted }
  - { from: thu, to: screen, kind: hidden }
`
	diff := diffOf(t, good, reordered)
	if diff.File == "" {
		t.Error("the files differ, but the file's diff is empty")
	}
	if summary := DiffSummary(diff); summary != "no change to the drawing; no new errors" {
		t.Errorf("a reordered file gave %q: %+v", summary, withoutFile(diff))
	}
}

func TestDiffComparesAnOlderFileThroughItsConvertedGraph(t *testing.T) {
	older := strings.Replace(good, currentAwml, `awml: "0.10"`, 1)
	diff := diffOf(t, older, good)
	if summary := DiffSummary(diff); summary != "no change to the drawing; no new errors" {
		t.Errorf("a 0.10 file against the same 0.11 file gave %q", summary)
	}
	if !strings.Contains(diff.File, "-awml: \"0.10\"\n+"+currentAwml+"\n") {
		t.Errorf("the file's diff compares the files as given: %q", diff.File)
	}
	relabelled := strings.Replace(older, "Kitchen screen", "Hall screen", 1)
	if changed := diffOf(t, relabelled, good).Parts.Changed; len(changed) != 1 || changed[0].ID != "screen" {
		t.Errorf("a 0.10 file relabelled gave %+v", changed)
	}
}

func TestDiffRefusesAnInvalidFileAsGraphDoes(t *testing.T) {
	bad := strings.Replace(good, "kind: ai", "kind: robot", 1)
	_, graphErr := GraphSources([]Source{{File: "new.yaml", Text: []byte(bad)}}, "")
	_, err := DiffSources(Source{File: "old.yaml", Text: []byte(good)}, Source{File: "new.yaml", Text: []byte(bad)})
	if graphErr == nil || err == nil || err.Error() != graphErr.Error() {
		t.Errorf("diff refused %v, graph %v", err, graphErr)
	}
	// Only a file of an older version is converted: one of an unknown version, or with its version
	// unquoted, is refused as graph refuses it.
	for _, version := range []string{`awml: "1.0"`, `awml: 0.11`, `awml: 0.10`} {
		bad := strings.Replace(good, currentAwml, version, 1)
		_, graphErr := GraphSources([]Source{{File: "new.yaml", Text: []byte(bad)}}, "")
		_, err := DiffSources(Source{File: "old.yaml", Text: []byte(good)}, Source{File: "new.yaml", Text: []byte(bad)})
		if graphErr == nil || err == nil || err.Error() != graphErr.Error() {
			t.Errorf("with %s diff refused %v, graph %v", version, err, graphErr)
		}
	}
	description := currentAwml + "\nplatform: { id: scripts, label: Scripts }\noff_for_up_to: PT0S\nsteps: code\nagents: []\ncalls: any\nholds: []\n"
	if _, err := DiffSources(Source{File: "old.yaml", Text: []byte(description)}, Source{File: "new.yaml", Text: []byte(good)}); err == nil {
		t.Error("diff took a platform description")
	}
}

func TestDiffGivesTheFilesUnifiedDiffWithThreeLinesOfContext(t *testing.T) {
	old := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n"
	new := "a\nb\nc\nd\nE\nf\ng\nh\ni\nj\nk\n"
	want := "--- old.yaml\n+++ new.yaml\n@@ -2,9 +2,10 @@\n b\n c\n d\n-e\n+E\n f\n g\n h\n i\n j\n+k\n"
	if got := unifiedDiff("old.yaml", "new.yaml", old, new); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	old = "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n"
	new = "0\n1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11"
	want = "--- old.yaml\n+++ new.yaml\n@@ -1,3 +1,4 @@\n+0\n 1\n 2\n 3\n@@ -8,5 +9,4 @@\n 8\n 9\n 10\n-11\n-12\n+11\n\\ No newline at end of file\n"
	if got := unifiedDiff("old.yaml", "new.yaml", old, new); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// Changes no more than six lines apart share a hunk, as diff -u gives them.
	old = "1\n2\n3\n4\n5\n6\n"
	new = "0\n" + old + "7\n"
	want = "--- old.yaml\n+++ new.yaml\n@@ -1,6 +1,8 @@\n+0\n 1\n 2\n 3\n 4\n 5\n 6\n+7\n"
	if got := unifiedDiff("old.yaml", "new.yaml", old, new); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := unifiedDiff("old.yaml", "new.yaml", old, old); got != "" {
		t.Errorf("the same file gave %q", got)
	}
	if got, want := unifiedDiff("old.yaml", "new.yaml", "", "a\n"), "--- old.yaml\n+++ new.yaml\n@@ -0,0 +1 @@\n+a\n"; got != want {
		t.Errorf("from nothing got %q", got)
	}
}

func TestTheFilesDiffKeepsEveryLineOfBoth(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	text := func() []string {
		lines := make([]string, random.Intn(30))
		for i := range lines {
			lines[i] = string(rune('a'+random.Intn(4))) + "\n"
		}
		return lines
	}
	for n := 0; n < 500; n++ {
		a, b := text(), text()
		var old, new []string
		ops, _ := diffOps(a, b, len(a)+len(b))
		for _, op := range ops {
			if op.kind != '+' {
				old = append(old, op.text)
			}
			if op.kind != '-' {
				new = append(new, op.text)
			}
		}
		if strings.Join(old, "") != strings.Join(a, "") || strings.Join(new, "") != strings.Join(b, "") {
			t.Fatalf("the diff of %q and %q loses lines", a, b)
		}
	}
}

func TestTheFilesDiffKeepsItsMemoryToTheChange(t *testing.T) {
	var old, new strings.Builder
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&old, "line %d\n", i)
		if i%5 == 0 {
			fmt.Fprintf(&new, "changed %d\n", i)
		} else {
			fmt.Fprintf(&new, "line %d\n", i)
		}
	}
	var before, after goruntime.MemStats
	goruntime.ReadMemStats(&before)
	got := unifiedDiff("old.yaml", "new.yaml", old.String(), new.String())
	goruntime.ReadMemStats(&after)
	if !strings.Contains(got, "-line 4995\n+changed 4995\n") {
		t.Errorf("the diff of 1,000 lines changed misses the last: %q", got[len(got)-200:])
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 64<<20 {
		t.Errorf("the diff of two files of 5,000 lines, 1,000 changed, took %d MB", used>>20)
	}
}

func TestTheFilesDiffSaysWhenTheyDifferInTooManyLines(t *testing.T) {
	var old, new strings.Builder
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&old, "old %d\n", i)
		fmt.Fprintf(&new, "new %d\n", i)
	}
	want := fmt.Sprintf("--- old.yaml\n+++ new.yaml\nThe files differ in more than %d lines, too many to show.\n", maxFileDiffLines)
	if got := unifiedDiff("old.yaml", "new.yaml", old.String(), new.String()); got != want {
		t.Errorf("two files of 3,000 lines, none the same, gave %.200q", got)
	}
}

func TestDiffJSONHasEveryListEvenWhenEmpty(t *testing.T) {
	data, err := json.Marshal(diffOf(t, good, good))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"parts":{"added":[],"removed":[],"changed":[]},"scopes":{"added":[],"removed":[],"changed":[]},"notes":{"added":[],"removed":[],"changed":[]},"lines":{"added":[],"removed":[],"changed":[]},"errors":{"new":[],"fixed":[]},"file":""}`
	if string(data) != want {
		t.Errorf("got %s", data)
	}
}

func TestDiffSummarySaysWhatChanged(t *testing.T) {
	diff := Diff{
		Parts:  PartsDiff{Added: make([]GraphPart, 2), Changed: make([]ChangedItem, 1), Removed: make([]RemovedPart, 1)},
		Lines:  LinesDiff{Added: make([]GraphLine, 2), Removed: make([]GraphLine, 2)},
		Errors: ErrorsDiff{},
	}
	if got, want := DiffSummary(diff), "2 parts added, 1 changed, 1 removed; 2 lines added, 2 removed; no new errors"; got != want {
		t.Errorf("got %q", got)
	}
	diff = Diff{Scopes: ItemsDiff[GraphGroup]{Removed: make([]GraphGroup, 1)}, Notes: ItemsDiff[GraphComment]{Changed: make([]ChangedItem, 1)},
		Errors: ErrorsDiff{New: make([]GraphLine, 1), Fixed: make([]GraphLine, 2)}}
	if got, want := DiffSummary(diff), "1 scope removed; 1 note changed; 1 new error, 2 fixed"; got != want {
		t.Errorf("got %q", got)
	}
}

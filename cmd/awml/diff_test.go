package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrismdp/awml"
)

// relabelled is the dinners with the plan relabelled and a context added that the plan writes to.
var relabelled = strings.Replace(good, `label: "Plan next week's dinners", in: family }`,
	`label: "Plan the week's dinners", in: family }
  - { id: meals, kind: context, label: Meal plan, in: family }`, 1) + "  - { from: plan, to: meals, kind: data }\n"

func TestDiffPrintsWhatChangedAsJSON(t *testing.T) {
	dir := t.TempDir()
	old, new := filepath.Join(dir, "old.yaml"), filepath.Join(dir, "new.yaml")
	writeAt(t, old, good)
	writeAt(t, new, relabelled)
	diff, err := awml.DiffSources(awml.Source{File: old, Text: []byte(good)}, awml.Source{File: new, Text: []byte(relabelled)})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(diff)
	if r := awmlRun("diff", old, new); r != (result{0, string(data) + "\n", ""}) {
		t.Errorf("diff gave %+v", r)
	}
	if len(diff.Parts.Added) != 1 || len(diff.Parts.Changed) != 1 || len(diff.Lines.Added) != 1 || !strings.HasPrefix(diff.File, "--- "+old+"\n+++ "+new+"\n@@ ") {
		t.Errorf("the diff is %+v", diff)
	}
}

func TestDiffTextIsForAPerson(t *testing.T) {
	dir := t.TempDir()
	old, new := filepath.Join(dir, "old.yaml"), filepath.Join(dir, "new.yaml")
	writeAt(t, old, good)
	writeAt(t, new, relabelled)
	r := awmlRun("diff", "--text", old, new)
	want := `1 part added, 1 changed; 1 line added; no new errors

Parts added:
  meals (context): Meal plan

Parts changed:
  plan
    label: "Plan next week's dinners" -> "Plan the week's dinners"

Lines added:
  plan -> meals (data)

--- ` + old + `
+++ ` + new + `
`
	if r.code != 0 || r.stderr != "" || !strings.HasPrefix(r.stdout, want) || !strings.Contains(r.stdout, "\n+  - { from: plan, to: meals, kind: data }\n") {
		t.Errorf("diff --text gave %+v", r)
	}
}

func TestDiffRefusesAnInvalidFileAndAMistakeInTheCommand(t *testing.T) {
	old := write(t, "old.yaml", good)
	broken := write(t, "bad.yaml", bad)
	if r, graph := awmlRun("diff", old, broken), awmlRun("graph", broken); r.code != 1 || r.stdout != "" || r.stderr != graph.stderr || r.stderr == "" {
		t.Errorf("diff of an invalid file gave %+v, where graph gave %+v", r, graph)
	}
	use := "usage: awml diff [-h] [--text] old new\n"
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"diff"}, use + "awml diff: error: the following arguments are required: old, new\n"},
		{[]string{"diff", old}, use + "awml diff: error: the following arguments are required: new\n"},
		{[]string{"diff", old, old, old}, usage + "awml: error: unrecognized arguments: " + old + "\n"},
	} {
		if r := awmlRun(c.args...); r != (result{2, "", c.want}) {
			t.Errorf("awml %q gave %+v", c.args, r)
		}
	}
	if r := awmlRun("diff", "--help"); r.code != 0 || !strings.HasPrefix(r.stdout, use) {
		t.Errorf("diff --help gave %+v", r)
	}
}

func writeAt(t *testing.T, path, src string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

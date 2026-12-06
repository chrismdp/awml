package awml

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// A Diff is what changed between two files of one workflow, as awml diff gives it: the parts,
// scopes, comments and lines of their security views' graphs added, removed or changed, matched by
// id, and a line by its from, to and kind; the red lines new to the second and gone from it; and a
// unified diff of the two files as given.
type Diff struct {
	Parts  PartsDiff               `json:"parts"`
	Scopes ItemsDiff[GraphGroup]   `json:"scopes"`
	Notes  ItemsDiff[GraphComment] `json:"notes"`
	Lines  LinesDiff               `json:"lines"`
	Errors ErrorsDiff              `json:"errors"`
	File   string                  `json:"file"`
}

// PartsDiff is the parts added, removed and changed. A part removed lists the lines that went with
// it.
type PartsDiff struct {
	Added   []GraphPart   `json:"added"`
	Removed []RemovedPart `json:"removed"`
	Changed []ChangedItem `json:"changed"`
}

// A RemovedPart is a part only in the first graph, with each line of that graph to or from it.
type RemovedPart struct {
	GraphPart
	Lines []GraphLine `json:"lines"`
}

// ItemsDiff is the scopes or comments added, removed and changed.
type ItemsDiff[T any] struct {
	Added   []T           `json:"added"`
	Removed []T           `json:"removed"`
	Changed []ChangedItem `json:"changed"`
}

// A ChangedItem is a part, scope or comment in both graphs, with each field that differs.
type ChangedItem struct {
	ID     string        `json:"id"`
	Fields []FieldChange `json:"fields"`
}

// A FieldChange is a field as the graph gives it, in the first graph and in the second.
type FieldChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// LinesDiff is the lines added, removed and changed.
type LinesDiff struct {
	Added   []GraphLine   `json:"added"`
	Removed []GraphLine   `json:"removed"`
	Changed []ChangedLine `json:"changed"`
}

// A ChangedLine is a line in both graphs, by its from, to and kind, with each field that differs.
type ChangedLine struct {
	From   string        `json:"from"`
	To     string        `json:"to"`
	Kind   string        `json:"kind"`
	Fields []FieldChange `json:"fields"`
}

// ErrorsDiff is the red lines only in the second graph, as it gives them, and those only in the
// first, as it gave them.
type ErrorsDiff struct {
	New   []GraphLine `json:"new"`
	Fixed []GraphLine `json:"fixed"`
}

// DiffSources compares two files of one workflow, as awml diff does. Each is read as awml graph
// reads it, after converting a file of an older version to the current one, and refused as awml
// graph refuses it. A file given without a name is called old or new in the unified diff.
func DiffSources(old, new Source) (Diff, error) {
	before, beforeIn, err := diffGraph(old)
	if err != nil {
		return Diff{}, err
	}
	after, afterIn, err := diffGraph(new)
	if err != nil {
		return Diff{}, err
	}
	diff := Diff{File: unifiedDiff(nameOr(old.File, "old"), nameOr(new.File, "new"), string(old.Text), string(new.Text))}

	written := func(in map[string]string) func(GraphPart) GraphPart {
		return func(p GraphPart) GraphPart { p.In = in[p.ID]; return p }
	}
	added, removed, changed := diffItems(before.Parts, after.Parts, func(p GraphPart) string { return p.ID },
		func(o, n GraphPart) []FieldChange {
			return fieldChanges(written(beforeIn)(o), written(afterIn)(n), "id")
		})
	diff.Parts = PartsDiff{Added: added, Removed: []RemovedPart{}, Changed: changed}
	for _, part := range removed {
		lines := []GraphLine{}
		for _, line := range drawnLines(before) {
			if line.From == part.ID || line.To == part.ID {
				lines = append(lines, line)
			}
		}
		diff.Parts.Removed = append(diff.Parts.Removed, RemovedPart{part, lines})
	}

	// A scope's colours follow its place among the scopes, which is order, not a change.
	diff.Scopes.Added, diff.Scopes.Removed, diff.Scopes.Changed = diffItems(before.Groups, after.Groups,
		func(g GraphGroup) string { return g.ID },
		func(o, n GraphGroup) []FieldChange { return fieldChanges(o, n, "id", "stroke", "color") })
	diff.Notes.Added, diff.Notes.Removed, diff.Notes.Changed = diffItems(before.Comments, after.Comments,
		func(c GraphComment) string { return c.ID },
		func(o, n GraphComment) []FieldChange {
			o.In, n.In = beforeIn[o.ID], afterIn[n.ID]
			return fieldChanges(o, n, "id")
		})
	diff.Lines, diff.Errors = diffLines(drawnLines(before), drawnLines(after))
	return diff, nil
}

// diffGraph gives the security view's graph of a file, converted first if it's of an older
// version, and the in each part and comment is written with, since one written with none is drawn
// beside another part, chosen by the order of the lines.
func diffGraph(source Source) (Graph, map[string]string, error) {
	if source.Unreadable == "" {
		if doc, err := Parse(source.Text); err == nil {
			if file, ok := doc.(*Map); ok && isOneOf(file.get("awml"), olderFormats...) && !file.has("platform") {
				converted, _, _, err := ConvertSources([]Source{source}, "")
				if err != nil {
					return Graph{}, nil, err
				}
				source.Text = converted
			}
		}
	}
	graph, err := GraphSources([]Source{source}, "")
	if err != nil {
		return Graph{}, nil, err
	}
	doc, _ := Parse(source.Text)
	in := map[string]string{}
	for _, part := range items(doc.(*Map), "parts") {
		in[str(part, "id")] = str(part, "in")
	}
	return graph, in, nil
}

func nameOr(name, otherwise string) string {
	if name == "" {
		return otherwise
	}
	return name
}

// drawnLines gives a graph's lines but its hidden ones, which steer the layout only.
func drawnLines(g Graph) []GraphLine {
	lines := []GraphLine{}
	for _, line := range g.Lines {
		if line.Kind != "hidden" {
			lines = append(lines, line)
		}
	}
	return lines
}

// diffItems matches items by id: those only in the second are added, in its order, those only in
// the first removed, in its order, and those in both with fields that differ changed, in the
// second's order.
func diffItems[T any](old, new []T, id func(T) string, compare func(o, n T) []FieldChange) (added, removed []T, changed []ChangedItem) {
	added, removed, changed = []T{}, []T{}, []ChangedItem{}
	before, after := map[string]T{}, map[string]bool{}
	for _, item := range old {
		before[id(item)] = item
	}
	for _, item := range new {
		after[id(item)] = true
		o, ok := before[id(item)]
		if !ok {
			added = append(added, item)
		} else if fields := compare(o, item); len(fields) != 0 {
			changed = append(changed, ChangedItem{ID: id(item), Fields: fields})
		}
	}
	for _, item := range old {
		if !after[id(item)] {
			removed = append(removed, item)
		}
	}
	return added, removed, changed
}

// fieldChanges gives each field of two graph items that differs, by its name in the JSON, in the
// order the item gives its fields, but those skipped. A list is compared whatever its order.
func fieldChanges(old, new any, skip ...string) []FieldChange {
	var changes []FieldChange
	o, n := reflect.ValueOf(old), reflect.ValueOf(new)
	for i := 0; i < o.NumField(); i++ {
		name, _, _ := strings.Cut(o.Type().Field(i).Tag.Get("json"), ",")
		if isOneOf(name, skip...) {
			continue
		}
		from, to := fieldValue(o.Field(i)), fieldValue(n.Field(i))
		if list, ok := from.([]string); ok {
			if !reflect.DeepEqual(sorted(list), sorted(to.([]string))) {
				changes = append(changes, FieldChange{Field: name, From: from, To: to})
			}
		} else if from != to {
			changes = append(changes, FieldChange{Field: name, From: from, To: to})
		}
	}
	return changes
}

// fieldValue gives a field's value, an empty list for none.
func fieldValue(v reflect.Value) any {
	if list, ok := v.Interface().([]string); ok && list == nil {
		return []string{}
	}
	return v.Interface()
}

func sorted(list []string) []string {
	list = append([]string{}, list...)
	sort.Strings(list)
	return list
}

type lineKey struct{ from, to, kind string }

// diffLines matches lines by their from, to and kind. Where several lines share those, one the
// same in both is matched first, then the rest in order. A red line matched with one that isn't
// red, or not matched, is a new error, or a fixed one.
func diffLines(old, new []GraphLine) (LinesDiff, ErrorsDiff) {
	key := func(l GraphLine) lineKey { return lineKey{l.From, l.To, l.Kind} }
	compare := func(o, n GraphLine) []FieldChange { return fieldChanges(o, n, "from", "to", "kind") }
	matched := make([]int, len(new))
	taken := make([]bool, len(old))
	for j := range matched {
		matched[j] = -1
	}
	for _, same := range []bool{true, false} {
		for j, n := range new {
			for i, o := range old {
				if matched[j] < 0 && !taken[i] && key(o) == key(n) && (!same || len(compare(o, n)) == 0) {
					matched[j], taken[i] = i, true
				}
			}
		}
	}
	lines := LinesDiff{Added: []GraphLine{}, Removed: []GraphLine{}, Changed: []ChangedLine{}}
	errors := ErrorsDiff{New: []GraphLine{}, Fixed: []GraphLine{}}
	for j, n := range new {
		if matched[j] < 0 {
			lines.Added = append(lines.Added, n)
			if len(n.Breaks) != 0 {
				errors.New = append(errors.New, n)
			}
			continue
		}
		o := old[matched[j]]
		if fields := compare(o, n); len(fields) != 0 {
			lines.Changed = append(lines.Changed, ChangedLine{From: n.From, To: n.To, Kind: n.Kind, Fields: fields})
		}
		if len(n.Breaks) != 0 && len(o.Breaks) == 0 {
			errors.New = append(errors.New, n)
		}
	}
	matchedFrom := map[int]int{}
	for j, i := range matched {
		if i >= 0 {
			matchedFrom[i] = j
		}
	}
	for i, o := range old {
		j, ok := matchedFrom[i]
		if !ok {
			lines.Removed = append(lines.Removed, o)
		}
		if len(o.Breaks) != 0 && (!ok || len(new[j].Breaks) == 0) {
			errors.Fixed = append(errors.Fixed, o)
		}
	}
	return lines, errors
}

// DiffSummary says in one line how many of each were added, changed and removed, and how many
// errors are new and how many fixed, as awml diff --text starts.
func DiffSummary(d Diff) string {
	var said []string
	for _, kind := range []struct {
		noun                    string
		added, changed, removed int
	}{
		{"part", len(d.Parts.Added), len(d.Parts.Changed), len(d.Parts.Removed)},
		{"scope", len(d.Scopes.Added), len(d.Scopes.Changed), len(d.Scopes.Removed)},
		{"note", len(d.Notes.Added), len(d.Notes.Changed), len(d.Notes.Removed)},
		{"line", len(d.Lines.Added), len(d.Lines.Changed), len(d.Lines.Removed)},
	} {
		var counts []string
		for _, count := range []struct {
			n    int
			verb string
		}{{kind.added, "added"}, {kind.changed, "changed"}, {kind.removed, "removed"}} {
			if count.n == 0 {
				continue
			}
			if len(counts) == 0 {
				counts = append(counts, fmt.Sprintf("%s %s", counted(count.n, kind.noun), count.verb))
			} else {
				counts = append(counts, fmt.Sprintf("%d %s", count.n, count.verb))
			}
		}
		if counts != nil {
			said = append(said, strings.Join(counts, ", "))
		}
	}
	if said == nil {
		said = []string{"no change to the drawing"}
	}
	errors := "no new errors"
	if len(d.Errors.New) != 0 {
		errors = counted(len(d.Errors.New), "new error")
	}
	if len(d.Errors.Fixed) != 0 {
		errors += fmt.Sprintf(", %d fixed", len(d.Errors.Fixed))
	}
	return strings.Join(append(said, errors), "; ")
}

// counted gives a number of things, the noun plural unless there's one.
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// DiffText gives a diff for a person to read, as awml diff --text prints it: its summary, then each
// list that has anything in it, then the files' unified diff.
func DiffText(d Diff) string {
	var out strings.Builder
	out.WriteString(DiffSummary(d) + "\n")
	section := func(heading string, entries []string) {
		if len(entries) == 0 {
			return
		}
		out.WriteString("\n" + heading + ":\n")
		for _, entry := range entries {
			out.WriteString(entry)
		}
	}
	part := func(p GraphPart) string { return fmt.Sprintf("  %s (%s): %s\n", p.ID, p.Kind, flat(p.Label)) }
	labelled := func(id, label string) string { return fmt.Sprintf("  %s: %s\n", id, flat(label)) }
	line := func(l GraphLine) string {
		s := fmt.Sprintf("  %s -> %s (%s)", l.From, l.To, l.Kind)
		if l.Label != "" {
			s += ": " + flat(l.Label)
		}
		return s + "\n"
	}
	changes := func(id string, fields []FieldChange) string {
		s := "  " + id + "\n"
		for _, f := range fields {
			s += fmt.Sprintf("    %s: %s -> %s\n", f.Field, shownValue(f.From), shownValue(f.To))
		}
		return s
	}
	each := func(n int, entry func(int) string) []string {
		entries := make([]string, n)
		for i := range entries {
			entries[i] = entry(i)
		}
		return entries
	}
	section("Parts added", each(len(d.Parts.Added), func(i int) string { return part(d.Parts.Added[i]) }))
	section("Parts changed", each(len(d.Parts.Changed), func(i int) string { return changes(d.Parts.Changed[i].ID, d.Parts.Changed[i].Fields) }))
	section("Parts removed", each(len(d.Parts.Removed), func(i int) string { return part(d.Parts.Removed[i].GraphPart) }))
	section("Scopes added", each(len(d.Scopes.Added), func(i int) string { return labelled(d.Scopes.Added[i].ID, d.Scopes.Added[i].Label) }))
	section("Scopes changed", each(len(d.Scopes.Changed), func(i int) string { return changes(d.Scopes.Changed[i].ID, d.Scopes.Changed[i].Fields) }))
	section("Scopes removed", each(len(d.Scopes.Removed), func(i int) string { return labelled(d.Scopes.Removed[i].ID, d.Scopes.Removed[i].Label) }))
	section("Notes added", each(len(d.Notes.Added), func(i int) string { return labelled(d.Notes.Added[i].ID, d.Notes.Added[i].Label) }))
	section("Notes changed", each(len(d.Notes.Changed), func(i int) string { return changes(d.Notes.Changed[i].ID, d.Notes.Changed[i].Fields) }))
	section("Notes removed", each(len(d.Notes.Removed), func(i int) string { return labelled(d.Notes.Removed[i].ID, d.Notes.Removed[i].Label) }))
	section("Lines added", each(len(d.Lines.Added), func(i int) string { return line(d.Lines.Added[i]) }))
	section("Lines changed", each(len(d.Lines.Changed), func(i int) string {
		l := d.Lines.Changed[i]
		return changes(fmt.Sprintf("%s -> %s (%s)", l.From, l.To, l.Kind), l.Fields)
	}))
	section("Lines removed", each(len(d.Lines.Removed), func(i int) string { return line(d.Lines.Removed[i]) }))
	red := func(l GraphLine) string {
		s := line(l)
		for _, breach := range l.Breaks {
			s += "    " + breach + "\n"
		}
		return s
	}
	section("New errors", each(len(d.Errors.New), func(i int) string { return red(d.Errors.New[i]) }))
	section("Fixed errors", each(len(d.Errors.Fixed), func(i int) string { return red(d.Errors.Fixed[i]) }))
	if d.File != "" {
		out.WriteString("\n" + d.File)
	}
	return out.String()
}

// flat gives a label on one line, each run of whitespace in it a space.
func flat(label string) string {
	return strings.Join(strings.Fields(label), " ")
}

// shownValue gives a field's value as text: text quoted, and a list in brackets.
func shownValue(v any) string {
	switch v := v.(type) {
	case string:
		return fmt.Sprintf("%q", v)
	case []string:
		quoted := make([]string, len(v))
		for i, s := range v {
			quoted[i] = fmt.Sprintf("%q", s)
		}
		return "[" + strings.Join(quoted, ", ") + "]"
	}
	return fmt.Sprint(v)
}

// diffContext is how many unchanged lines a unified diff gives around each change.
const diffContext = 3

// maxFileDiffLines is the most lines removed and added the files' diff is worked out for. Its memory
// grows with the square of their number, so past it the diff only says they're too many.
const maxFileDiffLines = 2000

type diffOp struct {
	kind byte
	text string
}

// unifiedDiff gives two texts' unified diff, as diff -u gives it, with three lines of context and
// the files named as given, or nothing when they're the same.
func unifiedDiff(oldName, newName, old, new string) string {
	if old == new {
		return ""
	}
	var out strings.Builder
	out.WriteString("--- " + oldName + "\n+++ " + newName + "\n")
	ops, ok := diffOps(splitLines(old), splitLines(new), maxFileDiffLines)
	if !ok {
		fmt.Fprintf(&out, "The files differ in more than %d lines, too many to show.\n", maxFileDiffLines)
		return out.String()
	}
	oldAt, newAt := make([]int, len(ops)+1), make([]int, len(ops)+1)
	for i, op := range ops {
		oldAt[i+1], newAt[i+1] = oldAt[i], newAt[i]
		if op.kind != '+' {
			oldAt[i+1]++
		}
		if op.kind != '-' {
			newAt[i+1]++
		}
	}
	for i := 0; i < len(ops); {
		for i < len(ops) && ops[i].kind == ' ' {
			i++
		}
		if i == len(ops) {
			break
		}
		start, end := max(i-diffContext, 0), i
		for {
			for end < len(ops) && ops[end].kind != ' ' {
				end++
			}
			next := end
			for next < len(ops) && ops[next].kind == ' ' {
				next++
			}
			if next == len(ops) || next-end > 2*diffContext {
				break
			}
			end = next
		}
		stop := min(end+diffContext, len(ops))
		fmt.Fprintf(&out, "@@ -%s +%s @@\n", hunkRange(oldAt[start], oldAt[stop]-oldAt[start]), hunkRange(newAt[start], newAt[stop]-newAt[start]))
		for _, op := range ops[start:stop] {
			out.WriteString(string(op.kind) + op.text)
			if !strings.HasSuffix(op.text, "\n") {
				out.WriteString("\n\\ No newline at end of file\n")
			}
		}
		i = stop
	}
	return out.String()
}

// hunkRange gives where a hunk starts in one file and how many lines it has there, as diff -u
// writes them: the line before it where it has none, and no count where it has one.
func hunkRange(before, count int) string {
	switch count {
	case 0:
		return fmt.Sprintf("%d,0", before)
	case 1:
		return fmt.Sprint(before + 1)
	}
	return fmt.Sprintf("%d,%d", before+1, count)
}

// splitLines gives a text's lines, each with its line break, if it has one.
func splitLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// diffOps gives the fewest lines to remove from a and add to make b, among those kept, by Myers's
// algorithm, removals before additions where they meet, or not ok where there are more than most.
// Each round keeps only the diagonals it reads, so the memory grows with the square of the lines
// removed and added, not with the files' length.
func diffOps(a, b []string, most int) (ops []diffOp, ok bool) {
	n, m := len(a), len(b)
	offset := n + m + 1
	v := make([]int, 2*offset+1)
	var trace [][]int
	for d := 0; d <= n+m; d++ {
		if d > most {
			return nil, false
		}
		// Round d reads the diagonals -d-1 to d+1.
		trace = append(trace, append([]int{}, v[offset-d-1:offset+d+2]...))
		done := false
		for k := -d; k <= d && !done; k += 2 {
			x := v[offset+k-1] + 1
			if k == -d || k != d && v[offset+k-1] < v[offset+k+1] {
				x = v[offset+k+1]
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[offset+k] = x
			done = x >= n && y >= m
		}
		if done {
			break
		}
	}
	x, y := n, m
	for d := len(trace) - 1; d >= 0; d-- {
		v, at := trace[d], d+1
		k := x - y
		previous := k - 1
		if k == -d || k != d && v[at+k-1] < v[at+k+1] {
			previous = k + 1
		}
		px := v[at+previous]
		py := px - previous
		for x > px && y > py {
			ops = append(ops, diffOp{' ', a[x-1]})
			x, y = x-1, y-1
		}
		if d > 0 {
			if x == px {
				ops = append(ops, diffOp{'+', b[y-1]})
			} else {
				ops = append(ops, diffOp{'-', a[x-1]})
			}
		}
		x, y = px, py
	}
	for i, j := 0, len(ops)-1; i < j; i, j = i+1, j-1 {
		ops[i], ops[j] = ops[j], ops[i]
	}
	// Within each run of changes, the lines removed come first.
	for start := 0; start < len(ops); {
		end := start
		for end < len(ops) && ops[end].kind != ' ' {
			end++
		}
		sort.SliceStable(ops[start:end], func(i, j int) bool { return ops[start+i].kind == '-' && ops[start+j].kind == '+' })
		start = end + 1
	}
	return ops, true
}

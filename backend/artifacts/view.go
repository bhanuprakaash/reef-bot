package artifacts

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"

	"reefbot/api"
)

// ViewText is what a bot and a job are told about a page Reef draws; {owner} is who it is for.
const ViewText = "When {owner} would rather look than read (a dashboard, a chart, a comparison, a plan with " +
	"dates, how something works), write <name>.view.json yourself from what you know or can look up: Reef " +
	`draws it as a page. It is {"title","sub"?,"blocks":[…]}, each block {"type", "title"?} and: text ` +
	"{text: Markdown}; stats {items:[{label,value,note?,tone?}]}; chart {kind: line, bar, stacked or donut, " +
	"labels, series:[{name,values}], unit?}; table {columns, rows of text, numbers or {tag,tone?}}; timeline " +
	"{items:[{when,title,text?,state?: done, now or next}]}; callout {title,text?,tone?}; steps " +
	"{items:[{title,text}]}; flow {nodes:[{id,label,note?,tone?}],edges:[[from,to,label?]]}; row {blocks}, " +
	"side by side; page {file: an .html artifact, height?}. tone is good, warn, bad or info. Put the answer " +
	"first, and only numbers you have."

// ParseView is the page a .view.json artifact holds. A block Reef can't draw is a "bad" one in its
// place, which says why; a file that is no view has only Why.
func ParseView(body []byte) api.View {
	none := func(why string) api.View { return api.View{Blocks: []api.ViewBlock{}, Why: why} }
	if len(body) > 1<<20 {
		return none("This file is over 1 MB.")
	}
	var raw any
	if err := json.Unmarshal(body, &raw); err != nil {
		return none("This file is not valid JSON: " + err.Error() + ".")
	}
	file, _ := raw.(map[string]any)
	title, _ := file["title"].(string)
	blocks, _ := file["blocks"].([]any)
	if title == "" || len(blocks) == 0 {
		return none("This file needs a title and a list of blocks.")
	}
	count := len(blocks)
	for _, b := range blocks {
		if m, _ := b.(map[string]any); m["type"] == "row" {
			parts, _ := m["blocks"].([]any)
			count += len(parts)
		}
	}
	if count > 100 {
		return none("This file has more than 100 blocks.")
	}
	sub, _ := file["sub"].(string)
	view := api.View{Title: title, Sub: sub}
	for i, b := range blocks {
		view.Blocks = append(view.Blocks, readBlock(b, fmt.Sprintf("Block %d", i+1), false))
	}
	return view
}

// readBlock is raw as the block that where names, or a bad one.
func readBlock(raw any, where string, inRow bool) api.ViewBlock {
	bad := func(why string) api.ViewBlock { return api.ViewBlock{Type: "bad", Why: why} }
	m, ok := raw.(map[string]any)
	if !ok {
		return bad(where + " is not an object.")
	}
	f := &fields{m: m}
	kind, _ := m["type"].(string)
	b := api.ViewBlock{Type: kind, Title: f.may("title")}
	switch kind {
	case "text":
		b.Text = f.need("text")
	case "stats":
		b.Items = list(f, "items", "a list of {label, value, note?, tone?}", 1, object(func(i *fields) api.ViewItem {
			value, ok := cell(i.m["value"])
			if !ok || value.Tag {
				i.wrong("value", "a string or a number")
			}
			return api.ViewItem{Title: i.need("label"), Value: &value, Note: i.may("note"), Tone: i.tone()}
		}))
	case "chart":
		b.Kind = f.oneOf("kind", "line, bar, stacked or donut", "line", "bar", "stacked", "donut")
		b.Unit = f.may("unit")
		b.Labels = list(f, "labels", "a list of strings", 1, str)
		b.Series = list(f, "series", "a list of {name, values: [numbers]}", 1, object(func(s *fields) api.ViewSeries {
			return api.ViewSeries{Name: s.need("name"), Values: list(s, "values", "a list of numbers", 1, number)}
		}))
	case "table":
		b.Columns = list(f, "columns", "a list of strings", 1, str)
		b.Rows = list(f, "rows", "a list of rows of strings, numbers or {tag, tone?}", 0,
			func(v any) ([]api.ViewCell, bool) { return each(v, 0, cell) })
	case "timeline":
		b.Items = list(f, "items", "a list of {when, title, text?, state?: done, now or next}", 1,
			object(func(i *fields) api.ViewItem {
				item := api.ViewItem{When: i.need("when"), Title: i.need("title"), Text: i.may("text")}
				if _, ok := i.m["state"]; ok {
					item.State = i.oneOf("state", "done, now or next", "done", "now", "next")
				}
				return item
			}))
	case "callout":
		b.Title, b.Text, b.Tone = f.need("title"), f.may("text"), f.tone()
	case "steps":
		b.Items = list(f, "items", "a list of {title, text}", 1, object(func(i *fields) api.ViewItem {
			return api.ViewItem{Title: i.need("title"), Text: i.need("text")}
		}))
	case "flow":
		b.Nodes = list(f, "nodes", "a list of {id, label, note?, tone?}", 1, object(func(n *fields) api.ViewNode {
			return api.ViewNode{ID: n.need("id"), Label: n.need("label"), Note: n.may("note"), Tone: n.tone()}
		}))
		b.Edges = list(f, "edges", "a list of [from, to, label?]", 0, edge)
	case "row":
		if inRow {
			return bad(where + " (row): a row can't hold a row.")
		}
		parts, _ := m["blocks"].([]any)
		if len(parts) == 0 {
			f.wrong("blocks", "a list of blocks")
		}
		for i, p := range parts {
			b.Blocks = append(b.Blocks, readBlock(p, fmt.Sprintf("%s, part %d", where, i+1), true))
		}
	case "page":
		b.Title, b.File = f.need("title"), f.need("file")
		if Kind(b.File) != "html" || hidden(b.File) || b.File != filepath.Base(b.File) {
			f.wrong("file", "the name of an .html artifact")
		}
		if v, ok := m["height"]; ok {
			height, _ := v.(float64)
			if height < 120 || height > 900 {
				f.wrong("height", "120 to 900")
			}
			b.Height = int(height)
		}
	default:
		return bad(fmt.Sprintf("%s: Reef has no block %.40q.", where, kind))
	}
	if f.why == "" {
		f.why = misfit(b)
	}
	if f.why != "" {
		return bad(fmt.Sprintf("%s (%s): %s", where, kind, f.why))
	}
	return b
}

// misfit is what is wrong with a block whose keys all read: too much of it, or parts that don't go
// together.
func misfit(b api.ViewBlock) string {
	switch b.Type {
	case "chart":
		switch {
		case len(b.Labels) > 500:
			return "a chart takes at most 500 labels."
		case len(b.Series) > 6:
			return "a chart takes at most 6 series."
		case slices.ContainsFunc(b.Series, func(s api.ViewSeries) bool { return len(s.Values) != len(b.Labels) }):
			return "each series needs one value a label."
		case b.Kind != "donut":
		case len(b.Series) > 1:
			return "a donut takes one series."
		case len(b.Labels) > 6:
			return "a donut takes at most 6 slices: fold the rest into Other."
		case slices.Min(b.Series[0].Values) < 0:
			return "a donut can't show a value below 0."
		case slices.Max(b.Series[0].Values) == 0:
			return "a donut needs a value above 0."
		}
	case "table":
		switch {
		case len(b.Columns) > 20:
			return "a table takes at most 20 columns."
		case len(b.Rows) > 1000:
			return "a table takes at most 1000 rows."
		case slices.ContainsFunc(b.Rows, func(r []api.ViewCell) bool { return len(r) != len(b.Columns) }):
			return "each row needs as many cells as there are columns."
		}
	case "flow":
		if len(b.Nodes) > 30 {
			return "a flow takes at most 30 nodes."
		}
		ids := map[string]bool{}
		for _, n := range b.Nodes {
			if ids[n.ID] {
				return fmt.Sprintf("two nodes have the id %.40q.", n.ID)
			}
			ids[n.ID] = true
		}
		for _, e := range b.Edges {
			for _, id := range []string{e.From, e.To} {
				if !ids[id] {
					return fmt.Sprintf("an edge joins %.40q, which is no node.", id)
				}
			}
		}
	}
	return ""
}

// fields reads the keys of one object of the file and keeps the first thing wrong with them.
type fields struct {
	m   map[string]any
	why string
}

func (f *fields) wrong(key, want string) {
	if f.why == "" {
		f.why = key + " must be " + want + "."
	}
}

// need is the string at key.
func (f *fields) need(key string) string {
	s, ok := f.m[key].(string)
	if !ok {
		f.wrong(key, "a string")
	}
	return s
}

// may is need for a key that can be left out.
func (f *fields) may(key string) string {
	if _, ok := f.m[key]; !ok {
		return ""
	}
	return f.need(key)
}

// oneOf is the string at key, which must be one of all.
func (f *fields) oneOf(key, want string, all ...string) string {
	s, _ := f.m[key].(string)
	if !slices.Contains(all, s) {
		f.wrong(key, want)
	}
	return s
}

func (f *fields) tone() string {
	if _, ok := f.m["tone"]; !ok {
		return ""
	}
	return f.oneOf("tone", "good, warn, bad or info", "good", "warn", "bad", "info")
}

// list is the array at key, of at least least elements, each one that read takes.
func list[T any](f *fields, key, want string, least int, read func(any) (T, bool)) []T {
	out, ok := each(f.m[key], least, read)
	if !ok {
		f.wrong(key, want)
	}
	return out
}

// each is v read an element at a time; ok is false when v is no such array.
func each[T any](v any, least int, read func(any) (T, bool)) (out []T, ok bool) {
	all, ok := v.([]any)
	ok = ok && len(all) >= least
	for _, x := range all {
		t, good := read(x)
		ok = ok && good
		out = append(out, t)
	}
	return out, ok
}

// object reads an element of a list that is an object with read.
func object[T any](read func(*fields) T) func(any) (T, bool) {
	return func(v any) (T, bool) {
		m, ok := v.(map[string]any)
		f := &fields{m: m}
		t := read(f)
		return t, ok && f.why == ""
	}
}

func str(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func number(v any) (float64, bool) {
	n, ok := v.(float64)
	return n, ok
}

// cell is a text, a number or a tag {tag, tone?}.
func cell(v any) (api.ViewCell, bool) {
	switch v := v.(type) {
	case string:
		return api.ViewCell{Text: v}, true
	case float64:
		return api.ViewCell{Number: &v}, true
	}
	return object(func(f *fields) api.ViewCell {
		return api.ViewCell{Tag: true, Text: f.need("tag"), Tone: f.tone()}
	})(v)
}

// edge is [from, to] or [from, to, label].
func edge(v any) (api.ViewEdge, bool) {
	all, _ := v.([]any)
	if len(all) < 2 || len(all) > 3 {
		return api.ViewEdge{}, false
	}
	var s [3]string
	for i, x := range all {
		var ok bool
		if s[i], ok = x.(string); !ok {
			return api.ViewEdge{}, false
		}
	}
	return api.ViewEdge{From: s[0], To: s[1], Label: s[2]}, true
}

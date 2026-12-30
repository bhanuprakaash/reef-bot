package artifacts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reefbot/api"
)

// of is n copies of item as a JSON array's elements.
func of(n int, item string) string { return strings.TrimSuffix(strings.Repeat(item+",", n), ",") }

func TestParseView(t *testing.T) {
	t.Parallel()
	t.Run("the three samples are drawn whole", func(t *testing.T) {
		t.Parallel()
		for name, want := range map[string]struct {
			title  string
			blocks int
		}{
			"dashboard.view.json": {"Job hunt", 3},
			"explainer.view.json": {"How a home loan is paid off", 2},
			"report.view.json":    {"Which backup plan for the family photos", 7},
		} {
			body, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			v := ParseView(body)
			if v.Why != "" || v.Title != want.title || len(v.Blocks) != want.blocks {
				t.Errorf("%s: why %q, title %q, %d blocks", name, v.Why, v.Title, len(v.Blocks))
			}
			if faults := badBlocks(v.Blocks); len(faults) != 0 {
				t.Errorf("%s: bad blocks %q", name, faults)
			}
		}
	})

	t.Run("figures, cells, tags and edges are read", func(t *testing.T) {
		t.Parallel()
		got, err := json.Marshal(ParseView([]byte(`{"title":"T","sub":"S","blocks":[
			{"type":"stats","items":[{"label":"Offers","value":1,"note":"by Friday","tone":"warn"}]},
			{"type":"table","columns":["a","b","c"],"rows":[["x",0,{"tag":"Offer","tone":"good"}]]},
			{"type":"flow","nodes":[{"id":"m","label":"Mac"},{"id":"d","label":"Disk"}],"edges":[["m","d"],["d","m","back"]]},
			{"type":"row","blocks":[{"type":"page","title":"Try","file":"Loan.HTM","height":300}]}]}`)))
		if err != nil {
			t.Fatal(err)
		}
		want := `{"title":"T","sub":"S","blocks":[` +
			`{"type":"stats","items":[{"title":"Offers","value":{"number":1},"note":"by Friday","tone":"warn"}]},` +
			`{"type":"table","columns":["a","b","c"],"rows":[[{"text":"x"},{"number":0},{"text":"Offer","tag":true,"tone":"good"}]]},` +
			`{"type":"flow","nodes":[{"id":"m","label":"Mac"},{"id":"d","label":"Disk"}],"edges":[{"from":"m","to":"d"},{"from":"d","to":"m","label":"back"}]},` +
			`{"type":"row","blocks":[{"type":"page","title":"Try","file":"Loan.HTM","height":300}]}],"why":""}`
		if string(got) != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	})

	t.Run("a block at every limit is drawn", func(t *testing.T) {
		t.Parallel()
		series := `{"name":"s","values":[` + of(500, "1") + `]}`
		var nodes []string
		for i := range 30 {
			nodes = append(nodes, `{"id":"`+strings.Repeat("n", i+1)+`","label":"l"}`)
		}
		blocks := []string{
			`{"type":"chart","kind":"line","labels":[` + of(500, `"l"`) + `],"series":[` + of(6, series) + `]}`,
			`{"type":"chart","kind":"donut","labels":[` + of(6, `"l"`) + `],"series":[{"name":"s","values":[0,0,0,0,0,1]}]}`,
			`{"type":"table","columns":[` + of(20, `"c"`) + `],"rows":[` + of(1000, `[`+of(20, "1")+`]`) + `]}`,
			`{"type":"table","columns":["c"],"rows":[]}`,
			`{"type":"flow","nodes":[` + strings.Join(nodes, ",") + `],"edges":[]}`,
			`{"type":"page","file":"a.html","height":120}`,
			`{"type":"page","title":"p","file":"a.html","height":900}`,
			`{"type":"row","blocks":[` + of(92, `{"type":"text","text":"t"}`) + `]}`,
		}
		v := ParseView([]byte(`{"title":"T","blocks":[` + strings.Join(blocks, ",") + `]}`))
		if v.Why != "" || len(badBlocks(v.Blocks)) != 0 {
			t.Errorf("why %q, bad blocks %q", v.Why, badBlocks(v.Blocks))
		}
	})

	t.Run("a block Reef can't draw is named in its place, and the rest stays", func(t *testing.T) {
		t.Parallel()
		chart := func(rest string) string { return `{"type":"chart","kind":"bar",` + rest + `}` }
		donut := func(labels, series string) string {
			return `{"type":"chart","kind":"donut","labels":[` + labels + `],"series":[` + series + `]}`
		}
		flow := func(nodes, edges string) string {
			return `{"type":"flow","nodes":[` + nodes + `],"edges":[` + edges + `]}`
		}
		const (
			oneSeries = `{"name":"s","values":[1]}`
			node      = `{"id":"a","label":"A"}`
		)
		for _, tt := range []struct{ name, block, want string }{
			{"no object", `"hello"`, "Block 2 is not an object."},
			{"no type", `{"text":"t"}`, `Block 2: Reef has no block "".`},
			{"an unknown type", `{"type":"gauge"}`, `Block 2: Reef has no block "gauge".`},
			{"a title that is no text", `{"type":"text","text":"t","title":4}`, "Block 2 (text): title must be a string."},
			{"no text", `{"type":"text"}`, "Block 2 (text): text must be a string."},
			{"a figure with no label", `{"type":"stats","items":[{"value":1}]}`,
				"Block 2 (stats): items must be a list of {label, value, note?, tone?}."},
			{"a figure whose value is a tag", `{"type":"stats","items":[{"label":"l","value":{"tag":"t"}}]}`,
				"Block 2 (stats): items must be a list of {label, value, note?, tone?}."},
			{"no figures", `{"type":"stats","items":[]}`,
				"Block 2 (stats): items must be a list of {label, value, note?, tone?}."},
			{"an unknown kind", `{"type":"chart","kind":"pie","labels":["a"],"series":[` + oneSeries + `]}`,
				"Block 2 (chart): kind must be line, bar, stacked or donut."},
			{"a value that is null", chart(`"labels":["a"],"series":[{"name":"s","values":[null]}]`),
				"Block 2 (chart): series must be a list of {name, values: [numbers]}."},
			{"a value short", chart(`"labels":["a","b"],"series":[` + oneSeries + `]`),
				"Block 2 (chart): each series needs one value a label."},
			{"501 labels", chart(`"labels":[` + of(501, `"l"`) + `],"series":[{"name":"s","values":[` + of(501, "1") + `]}]`),
				"Block 2 (chart): a chart takes at most 500 labels."},
			{"7 series", chart(`"labels":["a"],"series":[` + of(7, oneSeries) + `]`),
				"Block 2 (chart): a chart takes at most 6 series."},
			{"a donut of 2 series", donut(`"a"`, of(2, oneSeries)), "Block 2 (chart): a donut takes one series."},
			{"a donut of 7 slices", donut(of(7, `"a"`), `{"name":"s","values":[`+of(7, "1")+`]}`),
				"Block 2 (chart): a donut takes at most 6 slices: fold the rest into Other."},
			{"a donut below 0", donut(`"a","b"`, `{"name":"s","values":[2,-1]}`),
				"Block 2 (chart): a donut can't show a value below 0."},
			{"a donut of 0s", donut(`"a","b"`, `{"name":"s","values":[0,0]}`),
				"Block 2 (chart): a donut needs a value above 0."},
			{"a row a cell short", `{"type":"table","columns":["a","b"],"rows":[["x"]]}`,
				"Block 2 (table): each row needs as many cells as there are columns."},
			{"a cell that is a list", `{"type":"table","columns":["a"],"rows":[[[1]]]}`,
				"Block 2 (table): rows must be a list of rows of strings, numbers or {tag, tone?}."},
			{"21 columns", `{"type":"table","columns":[` + of(21, `"c"`) + `],"rows":[]}`,
				"Block 2 (table): a table takes at most 20 columns."},
			{"1001 rows", `{"type":"table","columns":["c"],"rows":[` + of(1001, "[1]") + `]}`,
				"Block 2 (table): a table takes at most 1000 rows."},
			{"an unknown state", `{"type":"timeline","items":[{"when":"w","title":"t","state":"later"}]}`,
				"Block 2 (timeline): items must be a list of {when, title, text?, state?: done, now or next}."},
			{"an unknown tone", `{"type":"callout","title":"t","tone":"red"}`,
				"Block 2 (callout): tone must be good, warn, bad or info."},
			{"a step with no text", `{"type":"steps","items":[{"title":"t"}]}`,
				"Block 2 (steps): items must be a list of {title, text}."},
			{"31 nodes", flow(of(31, node), ""), "Block 2 (flow): a flow takes at most 30 nodes."},
			{"61 edges", flow(node, of(61, `["a","a"]`)), "Block 2 (flow): a flow takes at most 60 edges."},
			{"an id twice", flow(of(2, node), ""), `Block 2 (flow): two nodes have the id "a".`},
			{"an edge to no node", flow(node, `["a","z"]`), `Block 2 (flow): an edge joins "z", which is no node.`},
			{"an edge of one end", flow(node, `["a"]`), "Block 2 (flow): edges must be a list of [from, to, label?]."},
			{"a row in a row", `{"type":"row","blocks":[{"type":"row","blocks":[]}]}`,
				"Block 2, part 1 (row): a row can't hold a row."},
			{"an empty row", `{"type":"row","blocks":[]}`, "Block 2 (row): blocks must be a list of blocks."},
			{"an unknown part", `{"type":"row","blocks":[{"type":"gauge"}]}`, `Block 2, part 1: Reef has no block "gauge".`},
			{"a page with a number for a title", `{"type":"page","title":7,"file":"a.html"}`,
				"Block 2 (page): title must be a string."},
			{"a page in a folder", `{"type":"page","title":"p","file":"../a.html"}`,
				"Block 2 (page): file must be the name of an .html artifact."},
			{"a page that is no .html", `{"type":"page","title":"p","file":"a.md"}`,
				"Block 2 (page): file must be the name of an .html artifact."},
			{"a page 901 high", `{"type":"page","title":"p","file":"a.html","height":901}`,
				"Block 2 (page): height must be 120 to 900."},
			{"a page 119 high", `{"type":"page","title":"p","file":"a.html","height":119}`,
				"Block 2 (page): height must be 120 to 900."},
		} {
			v := ParseView([]byte(`{"title":"T","blocks":[{"type":"text","text":"before"},` + tt.block +
				`,{"type":"text","text":"after"}]}`))
			if v.Why != "" || len(v.Blocks) != 3 || v.Blocks[0].Text != "before" || v.Blocks[2].Text != "after" {
				t.Errorf("%s: why %q, blocks %+v", tt.name, v.Why, v.Blocks)
				continue
			}
			if got := strings.Join(badBlocks(v.Blocks), "\n"); got != tt.want {
				t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
			}
		}
	})

	t.Run("a file that is no view has only why", func(t *testing.T) {
		t.Parallel()
		const needs = "This file needs a title and a list of blocks."
		text := `{"type":"text","text":"t"}`
		for _, tt := range []struct{ name, body, want string }{
			{"not JSON", `{"title":`, "This file is not valid JSON: unexpected end of JSON input."},
			{"a list", `[]`, needs},
			{"no title", `{"blocks":[` + text + `]}`, needs},
			{"no blocks", `{"title":"T","blocks":[]}`, needs},
			{"over 1 MB", `{"title":"` + strings.Repeat("a", 1<<20) + `"}`, "This file is over 1 MB."},
			{"101 blocks", `{"title":"T","blocks":[` + of(101, text) + `]}`, "This file has more than 100 blocks."},
			{"101 blocks with a row's parts", `{"title":"T","blocks":[{"type":"row","blocks":[` + of(100, text) + `]}]}`,
				"This file has more than 100 blocks."},
		} {
			v := ParseView([]byte(tt.body))
			want := api.View{Blocks: []api.ViewBlock{}, Why: tt.want}
			got, _ := json.Marshal(v)
			if wanted, _ := json.Marshal(want); string(got) != string(wanted) {
				t.Errorf("%s: %.200s, want %s", tt.name, got, wanted)
			}
		}
	})
}

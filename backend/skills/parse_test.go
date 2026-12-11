package skills

import "testing"

func TestParse_foldedDescription(t *testing.T) {
	t.Parallel()
	for name, header := range map[string]string{
		"folded":       "description: >\n  Writes Sam's weekly\n  status update.\n",
		"folded strip": "description: >-\n  Writes Sam's weekly\n  status update.\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sk := parse("weekly", "---\nname: weekly\n"+header+"license: MIT\n---\nThree bullets.\n")
			if sk.Description != "Writes Sam's weekly status update." || sk.Text != "Three bullets." {
				t.Errorf("parse gave %+v, want the description on one line and the text after the front matter", sk)
			}
		})
	}
}

package toolparam

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestExactShapeSubtreeRetainsArgvWithoutDisablingSiblingRepair(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"commands":{"type":"array","x-codrax-exact-shape":true,"items":{"type":"object","properties":{"argv":{"type":"array","items":{"type":"string"}}}}},"ordinary":{"type":"array","items":{"type":"string"}}}}`)
	for _, wire := range []string{`[{"argv":"two words"}]`, `[{"argv":["p",null]}]`, `[{"argv":["p","", "a b"]}]`} {
		raw := json.RawMessage(`{"commands":` + wire + `,"ordinary":"one"}`)
		got, _ := Normalize(raw, schema, types.ToolParamCompatConfig{Mode: types.ToolParamCompatRepair})
		var vals map[string]json.RawMessage
		if err := json.Unmarshal(got, &vals); err != nil {
			t.Fatal(err)
		}
		var argv []struct{ Argv any }
		var expected []struct{ Argv any }
		_ = json.Unmarshal(vals["commands"], &argv)
		_ = json.Unmarshal([]byte(wire), &expected)
		gb, _ := json.Marshal(argv)
		wb, _ := json.Marshal(expected)
		if string(gb) != string(wb) || string(vals["ordinary"]) != `["one"]` {
			t.Fatalf("cross-field repair mutated invocation or disabled compatible neighbor: %s", got)
		}
	}
}

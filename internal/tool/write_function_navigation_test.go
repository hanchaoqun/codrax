package tool

import (
	"maps"
	"testing"
)

func TestHMC464FunctionDeclarationBoundaries(t *testing.T) {
	const source = "async def run(\n    arg,\n):\n    return arg\n"
	for _, tc := range []struct {
		name, data string
		want       map[string][2]int
	}{
		{"async", source, map[string][2]int{"run": {1, 4}}},
		{"nested", "def outer():\n    def run(): pass\n", nil},
		{"method", "class Worker:\n    def run(self): pass\n", nil},
		{"duplicate", source + source, nil},
		{"decorated", "@wrapper\n" + source, nil},
		{"shadowed", source + "@wrapper\n" + source, nil},
		{"same_name_class", source + "class run: pass\n", nil},
		{"unrequested", "def unrelated(x): return x\n", nil},
		{"malformed", source + "def broken(", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := writeFunctionDefinitions([]byte(tc.data), []string{"run"}); !maps.Equal(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

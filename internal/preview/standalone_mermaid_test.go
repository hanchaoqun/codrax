package preview

import (
	"strings"
	"testing"
)

func TestStandaloneIncludesMermaidOnlyForDiagrams(t *testing.T) {
	plain, err := RenderStandaloneMarkdownHTML("plain", []byte("# Mermaid notes"))
	if err != nil {
		t.Fatal(err)
	}
	graph, err := RenderStandaloneMarkdownHTML("diagram", []byte("```mermaid\ngraph TD\n A-->B\n```"))
	if err != nil {
		t.Fatal(err)
	}
	lib, err := assets.ReadFile(mermaidAssetPath)
	if err != nil {
		t.Fatal(err)
	}
	script := safeInlineScript(string(lib))
	if strings.Contains(plain, script) || !strings.Contains(graph, script) {
		t.Fatal("standalone diagram runtime must follow the rendered diagram nodes")
	}
}

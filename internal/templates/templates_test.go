package templates

import (
	"bytes"
	"io/fs"
	"testing"
	"text/template"
)

// Every agent template must parse and render with a model filled in.
func TestAgentTemplatesRender(t *testing.T) {
	paths, err := fs.Glob(FS(), "agents/*.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 3 {
		t.Fatalf("expected 3 agent templates, got %v", paths)
	}
	for _, p := range paths {
		tmpl, err := template.ParseFS(FS(), p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		var out bytes.Buffer
		if err := tmpl.Execute(&out, struct{ Model string }{"provider/model"}); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if !bytes.Contains(out.Bytes(), []byte("model: provider/model")) {
			t.Errorf("%s: model not rendered", p)
		}
	}
}

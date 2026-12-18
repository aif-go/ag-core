package cmd_plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePluginsDescriptor(t *testing.T) {
	raw := `
# comment line
./auto
.
github.com/custom/ext/auto # inline comment
`
	got := ParsePluginsDescriptor("github.com/aif-go/ag-core/contribute/agnacos", raw)
	want := []string{
		"github.com/aif-go/ag-core/contribute/agnacos/auto",
		"github.com/aif-go/ag-core/contribute/agnacos",
		"github.com/custom/ext/auto",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestDiscoverAndRenderPlugins(t *testing.T) {
	mod1 := t.TempDir()
	mod2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(mod1, PluginsDescriptorFile), []byte("./auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod2, PluginsDescriptorFile), []byte("./auto\ngithub.com/other/pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	mods := []goListModule{
		{Path: "github.com/aif-go/ag-core/contribute/agnacos", Dir: mod1},
		{Path: "github.com/aif-go/ag-core/contribute/agapollo", Dir: mod2},
		{Path: "github.com/no-descriptor/mod", Dir: t.TempDir()},
	}

	imports, err := DiscoverPluginsFromModules(mods, []string{"github.com/other/pkg"})
	if err != nil {
		t.Fatalf("DiscoverPluginsFromModules failed: %v", err)
	}
	if len(imports) != 2 {
		t.Fatalf("expected 2 imports, got %v", imports)
	}
	if imports[0] != "github.com/aif-go/ag-core/contribute/agapollo/auto" ||
		imports[1] != "github.com/aif-go/ag-core/contribute/agnacos/auto" {
		t.Fatalf("unexpected sorted imports: %v", imports)
	}

	src, err := RenderPluginsFile("main", imports)
	if err != nil {
		t.Fatalf("RenderPluginsFile failed: %v", err)
	}
	text := string(src)
	if !strings.Contains(text, `_ "github.com/aif-go/ag-core/contribute/agnacos/auto"`) {
		t.Fatalf("missing nacos auto import in generated source:\n%s", text)
	}
	if !strings.Contains(text, "DO NOT EDIT") {
		t.Fatalf("missing generated header:\n%s", text)
	}
}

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

func TestRunPluginsAddWithLocalModule(t *testing.T) {
	// 1. 创建一个带 ag.plugins 的本地插件模块（不依赖外网，使用 replace 指向本地目录）
	pluginDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pluginDir, "go.mod"), []byte("module example.com/mockplugin\n\ngo 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, PluginsDescriptorFile), []byte("./auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "auto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "auto", "auto.go"), []byte("package auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. 创建主项目并 replace 本地插件模块
	appDir := t.TempDir()
	appGoMod := "module example.com/myapp\n\ngo 1.26.0\n\nreplace example.com/mockplugin => " + pluginDir + "\n"
	if err := os.WriteFile(filepath.Join(appDir, "go.mod"), []byte(appGoMod), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. 模拟 aggo plugins add example.com/mockplugin@v0.0.0（本地 replace 可用任意版本或直接 go get）
	if err := RunPluginsAdd([]string{"example.com/mockplugin@v0.0.0"}, Options{Dir: appDir, Out: defaultOutputFile}); err != nil {
		t.Fatalf("RunPluginsAdd failed: %v", err)
	}

	genBytes, err := os.ReadFile(filepath.Join(appDir, defaultOutputFile))
	if err != nil {
		t.Fatalf("read generated file failed: %v", err)
	}
	if !strings.Contains(string(genBytes), `_ "example.com/mockplugin/auto"`) {
		t.Fatalf("expected mockplugin/auto in zz_plugins_gen.go, got:\n%s", string(genBytes))
	}

	modBytes, err := os.ReadFile(filepath.Join(appDir, "go.mod"))
	if err != nil {
		t.Fatalf("read app go.mod failed: %v", err)
	}
	if !strings.Contains(string(modBytes), "example.com/mockplugin") {
		t.Fatalf("expected example.com/mockplugin retained in go.mod after tidy, got:\n%s", string(modBytes))
	}
}

func TestDiscoverSkipsIndirectModulesByDefault(t *testing.T) {
	directDir := t.TempDir()
	indirectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(directDir, PluginsDescriptorFile), []byte("./auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(indirectDir, PluginsDescriptorFile), []byte("./auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	mods := []goListModule{
		{Path: "github.com/aif-go/ag-core/contribute/agkitex", Dir: directDir, Indirect: false},
		{Path: "github.com/aif-go/ag-core/contribute/aghertz", Dir: indirectDir, Indirect: true},
	}

	// 默认跳过 Indirect 模块
	got, err := DiscoverPluginsFromModules(mods, nil)
	if err != nil {
		t.Fatalf("DiscoverPluginsFromModules failed: %v", err)
	}
	if len(got) != 1 || got[0] != "github.com/aif-go/ag-core/contribute/agkitex/auto" {
		t.Fatalf("expected only direct agkitex/auto, got %v", got)
	}

	// 开启 IncludeIndirect 时包含间接依赖
	gotAll, err := discoverPluginsFromModules(mods, Options{IncludeIndirect: true})
	if err != nil {
		t.Fatalf("discoverPluginsFromModules(IncludeIndirect) failed: %v", err)
	}
	if len(gotAll) != 2 {
		t.Fatalf("expected 2 plugins when IncludeIndirect=true, got %v", gotAll)
	}
}

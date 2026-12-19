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

func TestDiscoverIncludesDirectAndIndirectAndRendersExcludes(t *testing.T) {
	mod1 := t.TempDir()
	mod2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(mod1, PluginsDescriptorFile), []byte("./auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod2, PluginsDescriptorFile), []byte("./auto\ngithub.com/other/pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	mods := []goListModule{
		{Path: "github.com/aif-go/ag-core/contribute/agnacos", Dir: mod1, Indirect: true},
		{Path: "github.com/aif-go/ag-core/contribute/agapollo", Dir: mod2, Indirect: false},
		{Path: "github.com/no-descriptor/mod", Dir: t.TempDir()},
	}

	imports, err := DiscoverPluginsFromModules(mods, []string{"github.com/other/pkg"})
	if err != nil {
		t.Fatalf("DiscoverPluginsFromModules failed: %v", err)
	}
	if len(imports) != 2 {
		t.Fatalf("expected 2 imports (including indirect), got %v", imports)
	}
	if imports[0] != "github.com/aif-go/ag-core/contribute/agapollo/auto" ||
		imports[1] != "github.com/aif-go/ag-core/contribute/agnacos/auto" {
		t.Fatalf("unexpected sorted imports: %v", imports)
	}

	src, err := RenderPluginsFileWithExcludes("main", imports, []string{"github.com/other/pkg"})
	if err != nil {
		t.Fatalf("RenderPluginsFileWithExcludes failed: %v", err)
	}
	text := string(src)
	if !strings.Contains(text, `_ "github.com/aif-go/ag-core/contribute/agnacos/auto"`) {
		t.Fatalf("missing nacos auto import in generated source:\n%s", text)
	}
	if !strings.Contains(text, "// aggo:exclude github.com/other/pkg") {
		t.Fatalf("missing persisted exclude directive:\n%s", text)
	}
	if !strings.Contains(text, "DO NOT EDIT") {
		t.Fatalf("missing generated header:\n%s", text)
	}
}

func TestRunPluginsScanRemoveAndReAdd(t *testing.T) {
	if defaultOutputFile != "ag_plugins_gen.go" {
		t.Fatalf("expected defaultOutputFile=ag_plugins_gen.go, got %s", defaultOutputFile)
	}

	// 1. 创建两个带 ag.plugins 的本地插件模块，以及一个间接引用它们的公共库 common
	createPluginMod := func(modPath string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+modPath+"\n\ngo 1.26.0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, PluginsDescriptorFile), []byte("./auto\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "auto"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "auto", "auto.go"), []byte("package auto\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "lib.go"), []byte("package lib\nvar V = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	nacosDir := createPluginMod("example.com/mocknacos")
	hertzDir := createPluginMod("example.com/mockhertz")

	commonDir := t.TempDir()
	commonGoMod := "module example.com/online-common\n\ngo 1.26.0\n\nrequire (\n\texample.com/mocknacos v0.0.0\n\texample.com/mockhertz v0.0.0\n)\n"
	if err := os.WriteFile(filepath.Join(commonDir, "go.mod"), []byte(commonGoMod), 0o600); err != nil {
		t.Fatal(err)
	}
	commonSrc := "package common\n\nimport (\n\t_ \"example.com/mocknacos\"\n\t_ \"example.com/mockhertz\"\n)\nvar C = 1\n"
	if err := os.WriteFile(filepath.Join(commonDir, "common.go"), []byte(commonSrc), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. 创建业务应用，仅直接依赖 example.com/online-common（两个插件均为 indirect）
	appDir := t.TempDir()
	appGoMod := "module example.com/myapp\n\ngo 1.26.0\n\nrequire (\n\texample.com/online-common v0.0.0\n\texample.com/mocknacos v0.0.0 // indirect\n\texample.com/mockhertz v0.0.0 // indirect\n)\n\n" +
		"replace (\n\texample.com/online-common => " + commonDir + "\n\texample.com/mocknacos => " + nacosDir + "\n\texample.com/mockhertz => " + hertzDir + "\n)\n"
	if err := os.WriteFile(filepath.Join(appDir, "go.mod"), []byte(appGoMod), 0o600); err != nil {
		t.Fatal(err)
	}
	appMain := "package main\n\nimport \"example.com/online-common\"\n\nfunc main() { _ = common.C }\n"
	if err := os.WriteFile(filepath.Join(appDir, "main.go"), []byte(appMain), 0o600); err != nil {
		t.Fatal(err)
	}
	// 放一个旧版生成的 zz_plugins_gen.go，验证升级后会自动清理
	legacyFile := filepath.Join(appDir, legacyOutputFile)
	if err := os.WriteFile(legacyFile, []byte(generatedHeaderLine+"\n\npackage main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. 首次全量扫描：两个间接插件都应进入 ag_plugins_gen.go，且旧版 zz_plugins_gen.go 被自动移除
	if err := RunPluginsGen(Options{Dir: appDir}); err != nil {
		t.Fatalf("RunPluginsGen failed: %v", err)
	}
	if _, err := os.Stat(legacyFile); !os.IsNotExist(err) {
		t.Fatalf("expected legacy zz_plugins_gen.go to be removed")
	}
	outFile := filepath.Join(appDir, defaultOutputFile)
	gen1, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gen1), `_ "example.com/mocknacos/auto"`) ||
		!strings.Contains(string(gen1), `_ "example.com/mockhertz/auto"`) {
		t.Fatalf("expected both indirect plugins in initial full scan, got:\n%s", string(gen1))
	}

	// 4. 执行 remove mockhertz（短名）：应从 ag_plugins_gen.go 移除并持久化 exclude，再次执行 RunPluginsGen 也不会死灰复燃
	if err := RunPluginsRemove([]string{"mockhertz"}, Options{Dir: appDir}); err != nil {
		t.Fatalf("RunPluginsRemove failed: %v", err)
	}
	if err := RunPluginsGen(Options{Dir: appDir}); err != nil {
		t.Fatalf("RunPluginsGen after remove failed: %v", err)
	}
	gen2, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(gen2), `_ "example.com/mockhertz/auto"`) {
		t.Fatalf("expected mockhertz to remain excluded after re-scan, got:\n%s", string(gen2))
	}
	if !strings.Contains(string(gen2), `_ "example.com/mocknacos/auto"`) {
		t.Fatalf("expected mocknacos to remain enabled, got:\n%s", string(gen2))
	}

	// 5. 执行 add example.com/mockhertz：应解除 exclude 并重新写入 ag_plugins_gen.go
	if err := RunPluginsAdd([]string{"example.com/mockhertz"}, Options{Dir: appDir}); err != nil {
		t.Fatalf("RunPluginsAdd re-enable failed: %v", err)
	}
	gen3, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gen3), `_ "example.com/mockhertz/auto"`) {
		t.Fatalf("expected mockhertz to be re-enabled after add, got:\n%s", string(gen3))
	}
	if strings.Contains(string(gen3), "// aggo:exclude example.com/mockhertz/auto") {
		t.Fatalf("expected aggo:exclude directive for mockhertz to be cleared, got:\n%s", string(gen3))
	}
}

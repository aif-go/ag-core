package cmd_plugins

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aif-go/ag-core/tool/cmd/aggo/internal/rootcmd"
	"github.com/spf13/cobra"
)

const (
	// PluginsDescriptorFile 每个模块根目录下的自动装配声明文件名（类比 META-INF/spring/AutoConfiguration.imports）
	PluginsDescriptorFile = "ag.plugins"
	defaultOutputFile     = "zz_plugins_gen.go"
)

var (
	flagDir             string
	flagOut             string
	flagPkg             string
	flagExclude         []string
	flagIncludeIndirect bool
)

var cmdPlugins = &cobra.Command{
	Use:   "plugins",
	Short: "Scan ag.plugins descriptors across direct dependencies and generate zz_plugins_gen.go",
	Long: `Scan ag.plugins descriptor files in direct Go module dependencies (via go list -m -json all)
and generate a blank-import file (zz_plugins_gen.go) for zero-code plugin wiring with ag.Run().
Indirect transitive dependencies are skipped by default unless --include-indirect is set.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return RunPluginsGen(Options{
			Dir:             flagDir,
			Out:             flagOut,
			Pkg:             flagPkg,
			Exclude:         flagExclude,
			IncludeIndirect: flagIncludeIndirect,
		})
	},
}

var cmdPluginsAdd = &cobra.Command{
	Use:   "add <module[@version]...>",
	Short: "Fetch plugin module(s), regenerate zz_plugins_gen.go, and run go mod tidy",
	Long: `Atomically run "go get <module...>", regenerate zz_plugins_gen.go via "aggo plugins",
and run "go mod tidy" so newly added SPI plugins are never pruned by go mod tidy.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return RunPluginsAdd(args, Options{
			Dir:             flagDir,
			Out:             flagOut,
			Pkg:             flagPkg,
			Exclude:         flagExclude,
			IncludeIndirect: flagIncludeIndirect,
		})
	},
}

func init() {
	cmdPlugins.PersistentFlags().StringVarP(&flagDir, "dir", "d", ".", "target Go project directory")
	cmdPlugins.PersistentFlags().StringVarP(&flagOut, "out", "o", defaultOutputFile, "output generated Go file path (relative to --dir if not absolute)")
	cmdPlugins.PersistentFlags().StringVarP(&flagPkg, "pkg", "p", "", "target package name (auto-detected if empty)")
	cmdPlugins.PersistentFlags().StringSliceVar(&flagExclude, "exclude", nil, "plugin import paths to exclude")
	cmdPlugins.PersistentFlags().BoolVar(&flagIncludeIndirect, "include-indirect", false, "also scan indirect (transitive) Go module dependencies")
	cmdPlugins.AddCommand(cmdPluginsAdd)
	rootcmd.RegCommand(cmdPlugins)
}

// Options 控制 aggo plugins 生成行为。
type Options struct {
	Dir             string
	Out             string
	Pkg             string
	Exclude         []string
	IncludeIndirect bool
	ForceInclude    []string
}

// RunPluginsAdd 原子执行：go get <modules...> -> RunPluginsGen -> go mod tidy，
// 防止新增仅通过 ag.plugins 声明的插件被 go mod tidy 误删。
func RunPluginsAdd(modules []string, opts Options) error {
	if len(modules) == 0 {
		return fmt.Errorf("at least one module argument is required")
	}
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve project dir: %w", err)
	}

	getArgs := append([]string{"get"}, modules...)
	if err := runGoCommand(absDir, getArgs...); err != nil {
		return err
	}

	// go get 刚拉取且尚未被代码 import 的模块在 go.mod 中会暂时标记为 // indirect，
	// 将本次显式添加的模块加入 ForceInclude，生成 zz_plugins_gen.go 后再 tidy 即转为直接依赖。
	for _, m := range modules {
		modPath := strings.TrimSpace(m)
		if idx := strings.IndexByte(modPath, '@'); idx >= 0 {
			modPath = modPath[:idx]
		}
		if modPath != "" {
			opts.ForceInclude = append(opts.ForceInclude, modPath)
		}
	}

	if err := RunPluginsGen(opts); err != nil {
		return err
	}
	return runGoCommand(absDir, "mod", "tidy")
}

func runGoCommand(dir string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stdout = os.Stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go %s failed: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

type goListModule struct {
	Path     string `json:"Path"`
	Dir      string `json:"Dir"`
	Main     bool   `json:"Main"`
	Indirect bool   `json:"Indirect"`
}

// RunPluginsGen 扫描依赖模块中的 ag.plugins 声明并生成目标 Go 文件。
func RunPluginsGen(opts Options) error {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve project dir: %w", err)
	}

	outPath := opts.Out
	if outPath == "" {
		outPath = defaultOutputFile
	}
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(absDir, outPath)
	}

	mods, err := listGoModules(absDir)
	if err != nil {
		return err
	}

	imports, err := discoverPluginsFromModules(mods, opts)
	if err != nil {
		return err
	}

	pkgName := strings.TrimSpace(opts.Pkg)
	if pkgName == "" {
		pkgName = detectPackageName(filepath.Dir(outPath))
	}

	src, err := RenderPluginsFile(pkgName, imports)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := os.WriteFile(outPath, src, 0o644); err != nil {
		return fmt.Errorf("write generated file %s: %w", outPath, err)
	}

	fmt.Printf("aggo plugins: generated %s (%d plugin(s))\n", outPath, len(imports))
	for _, imp := range imports {
		fmt.Printf("  - %s\n", imp)
	}
	return nil
}

func listGoModules(dir string) ([]goListModule, error) {
	cmd := exec.Command("go", "list", "-m", "-json", "all")
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list -m -json all failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	dec := json.NewDecoder(&stdout)
	var mods []goListModule
	for {
		var m goListModule
		if err := dec.Decode(&m); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		mods = append(mods, m)
	}
	return mods, nil
}

// DiscoverPluginsFromModules 从直接依赖模块列表中扫描 ag.plugins 文件，解析、去重并排序得到完整 import 路径列表。
func DiscoverPluginsFromModules(mods []goListModule, exclude []string) ([]string, error) {
	return discoverPluginsFromModules(mods, Options{Exclude: exclude})
}

func isForceIncludedModule(modPath string, forceInclude []string) bool {
	for _, f := range forceInclude {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if f == modPath || strings.HasPrefix(f, modPath+"/") {
			return true
		}
	}
	return false
}

func discoverPluginsFromModules(mods []goListModule, opts Options) ([]string, error) {
	excludeSet := make(map[string]struct{}, len(opts.Exclude))
	for _, ex := range opts.Exclude {
		if t := strings.TrimSpace(ex); t != "" {
			excludeSet[t] = struct{}{}
		}
	}

	seen := make(map[string]struct{})
	var result []string

	for _, m := range mods {
		if m.Dir == "" || m.Path == "" {
			continue
		}
		if m.Indirect && !m.Main && !opts.IncludeIndirect && !isForceIncludedModule(m.Path, opts.ForceInclude) {
			continue
		}
		descPath := filepath.Join(m.Dir, PluginsDescriptorFile)
		data, err := os.ReadFile(descPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("read %s: %w", descPath, err)
		}
		entries := ParsePluginsDescriptor(m.Path, string(data))
		for _, imp := range entries {
			if _, excluded := excludeSet[imp]; excluded {
				continue
			}
			if _, ok := seen[imp]; !ok {
				seen[imp] = struct{}{}
				result = append(result, imp)
			}
		}
	}

	sort.Strings(result)
	return result, nil
}

// ParsePluginsDescriptor 解析 ag.plugins 文本内容，支持 # 注释、空行、"./subpkg" 相对模块路径或完整导入路径。
func ParsePluginsDescriptor(modulePath, content string) []string {
	var out []string
	lines := strings.Split(content, "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if line == "." {
			out = append(out, modulePath)
		} else if strings.HasPrefix(line, "./") {
			sub := strings.TrimPrefix(line, "./")
			sub = strings.Trim(sub, "/")
			if sub == "" {
				out = append(out, modulePath)
			} else {
				out = append(out, modulePath+"/"+sub)
			}
		} else {
			out = append(out, line)
		}
	}
	return out
}

func detectPackageName(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "main"
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == defaultOutputFile {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.PackageClauseOnly)
		if err == nil && f.Name != nil && f.Name.Name != "" {
			return f.Name.Name
		}
	}
	return "main"
}

// RenderPluginsFile 生成经过 gofmt 格式化的 zz_plugins_gen.go 源码。
func RenderPluginsFile(pkgName string, imports []string) ([]byte, error) {
	if pkgName == "" {
		pkgName = "main"
	}
	var buf bytes.Buffer
	buf.WriteString("// Code generated by aggo plugins. DO NOT EDIT.\n\n")
	buf.WriteString("package " + pkgName + "\n\n")
	if len(imports) > 0 {
		buf.WriteString("import (\n")
		for _, imp := range imports {
			buf.WriteString(fmt.Sprintf("\t_ %q\n", imp))
		}
		buf.WriteString(")\n")
	}
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format generated source: %w", err)
	}
	return formatted, nil
}

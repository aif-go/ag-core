package ag_conf

import (
	"github.com/aif-go/ag-core/ag/ag_conf/reader"
	"github.com/aif-go/ag-core/ag/ag_ext"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	AppConfKey = "app.conf"
)

type LocalConfigLoded string

var localConfLoadOnce sync.Once

// LoadLocalConfigToState 加载本地配置并返回一个标志，用于其他组件控制初始化顺序
func LoadLocalConfigToState(env IConfigurableEnvironment) (LocalConfigLoded, error) {
	err := LoadLocalConfig(env)
	return LocalConfigLoded("localConfigLoaded"), err
}

// LoadLocalConfig 加载本地配置 本地支持yaml|yml|properties后缀的三个文件
// 1. 先判断环境变量或者进程变量中是否配置app.conf对应的key的值,未配置取执行二进制文件中的app.suffix文件
// 2. 获取app.profile的环境的设置,例如dev,sit,uat等
// 3. 如果1的场景未配置，则按照app.suffix app_profile.suffix的顺序加载,后续的内容会覆盖前者
func LoadLocalConfig(env IConfigurableEnvironment) (rerr error) {
	localConfLoadOnce.Do( // TODO 能否切换幂等逻辑，能重复加载本地配置，非全局的控制，以适应不同场景的重复加载
		func() {
			rerr = LoadLocalConfigRepeatable(env)
		},
	)
	return
}

// LoadLocalConfigRepeatable 加载本地配置并执行本地解密（可重复调用）。
func LoadLocalConfigRepeatable(env IConfigurableEnvironment) (rerr error) {
	if err := LoadLocalConfigFilesOnly(env); err != nil {
		return err
	}
	return DecryptLocalConfig(env)
}

// LoadLocalConfigFilesOnly 仅加载本地配置文件（含 app.profile 对应文件），不触发解密，
// 供 bootstrap 阶段在加密器就绪前先读取本地参数。
func LoadLocalConfigFilesOnly(env IConfigurableEnvironment) error {
	return doLoadLocalConfig(env)
}

func doLoadLocalConfig(env IConfigurableEnvironment) error {
	slog.Info("--- LoadLocalConfig ---")
	appConf := env.GetProperty(AppConfKey)
	explicitConf := appConf != ""
	if !explicitConf {
		dir, err := os.Executable()
		if err != nil {
			return err
		}
		dir = filepath.Dir(dir)
		appConf = filepath.Join(dir, "app.yml")
		slog.Warn(fmt.Sprintf("app.conf not found, will use default value: %s", appConf))
	}

	fi, err := os.Stat(appConf)
	if err != nil {
		return err
	}

	if fi.IsDir() {
		return LoadConfigDir(env, appConf)
	}

	appConfFile, err := filepath.Abs(appConf)
	if err != nil {
		return err
	}
	slog.Info(fmt.Sprintf("config file: %s", appConfFile))

	if err := LoadConfigFile(env, appConfFile); err != nil {
		return err
	}

	// 若配置了 app.profile（如 dev/sit/uat），尝试加载同目录下优先级更高的 profile 配置文件（app_{profile}.ext）
	profile := strings.TrimSpace(env.GetProperty("app.profile"))
	if profile != "" {
		ext := filepath.Ext(appConfFile)
		base := strings.TrimSuffix(appConfFile, ext)
		profileFile := fmt.Sprintf("%s_%s%s", base, profile, ext)
		if pfi, perr := os.Stat(profileFile); perr == nil && !pfi.IsDir() {
			slog.Info(fmt.Sprintf("profile config file: %s", profileFile))
			ps, err := NewPropertySourceFromFile(profileFile)
			if err != nil {
				return err
			}
			// 插入在基础本地文件之前，使 profile 配置覆盖基础配置
			baseSourceName := fmt.Sprintf("%s-%s", SourceKeyLocalPrefix, appConfFile)
			if err := env.GetPropertySources().AddBefore(baseSourceName, ps); err != nil {
				env.GetPropertySources().AddLast(ps)
			}
		}
	}

	return nil
}

func LoadConfigFile(env IConfigurableEnvironment, appConfFile string) error {
	propertySource, err := NewPropertySourceFromFile(appConfFile)
	if err != nil {
		return err
	}
	env.GetPropertySources().AddLast(propertySource)
	return nil
}

func LoadConfigDir(env IConfigurableEnvironment, appConfFile string) error {
	// TODO loadDir
	err := fmt.Errorf("app.conf is a directory")
	slog.Error("loadConfigDir", "err", err)
	return err
}

func NewPropertySourceFromFile(confFile string) (IPropertySource, error) {
	context, err := os.ReadFile(confFile)
	if err != nil {
		return nil, err
	}
	acftype := format(confFile)
	reader, ok := reader.Readers[acftype]
	if !ok {
		return nil, fmt.Errorf("config type not supported: %s", acftype)
	}

	contextMap, err := reader(context)
	if err != nil {
		return nil, err
	}

	flatmapcontext, err := ag_ext.GetFlattenedMap(contextMap)
	if err != nil {
		return nil, err
	}

	sps := &MapPropertySource{ // TODO 本地配置文件是否应该比SYS优先级高？ FIXME 应该SYS < localfile < nacos < -D
		NamedPropertySource: NamedPropertySource{
			Name: fmt.Sprintf("%s-%s", SourceKeyLocalPrefix, confFile), // "[LOCAL]-xxxx"
		},
		Source: flatmapcontext,
	}
	return sps, nil
}

func format(name string) string {
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		return name[idx+1:]
	}
	return ""
}

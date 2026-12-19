package ag

import (
	"context"
	"log"
	"sync"

	"github.com/aif-go/ag-core/ag/ag_conf"
	"github.com/aif-go/ag-core/ag/ag_crypto"
	"github.com/aif-go/ag-core/ag/ag_log/agslog"
	"go.uber.org/fx"
)

var (
	registeredModulesMu sync.RWMutex
	registeredModules   []any
)

// RegisterModule 登记由 init() 自动装配的模块（StagedModule、fx.Option 或 ConditionalOpt），
// 供无参或少参调用 ag.Run() 时自动加载，实现类似 SpringApplication.run(args) 的单行 main() 体验。
func RegisterModule(modules ...any) {
	registeredModulesMu.Lock()
	defer registeredModulesMu.Unlock()
	for _, m := range modules {
		if m != nil {
			registeredModules = append(registeredModules, m)
		}
	}
}

func getRegisteredModules() []any {
	registeredModulesMu.RLock()
	defer registeredModulesMu.RUnlock()
	out := make([]any, len(registeredModules))
	copy(out, registeredModules)
	return out
}

// StagedModule 描述一个同时向 bootstrap 容器与主容器贡献组件的模块化单元。
// 业务代码只需在 ag.Run(...) 中引入一次，框架入口自动将 Bootstrap 切片送入引导容器、
// Main 与满足条件的 MainConditional 送入主容器；同名 StagedModule 以显式后传入者覆盖先注册者。
type StagedModule struct {
	Name            string
	Bootstrap       []fx.Option
	Main            []fx.Option
	MainConditional []ConditionalOpt
}

// BootstrapBinder 是仅在 bootstrap 容器中提供的无门槛配置绑定器，
// 用于在加密器与远程配置就绪前读取本地配置或环境变量，主容器中不提供此类型。
type BootstrapBinder interface {
	Bind(i any, name ...string) error
}

// IReadOnlyEnvironment 是主容器中暴露的只读配置环境接口，
// 依赖 SecretsReady 阶段完成，确保业务读取到的均为解密后的最终值。
type IReadOnlyEnvironment interface {
	ag_conf.IPropertyResolver
	Explain(key string) ag_conf.PropertyTrace
}

// ConditionalOpt 表示按 bootstrap 产物条件决定是否装载到主容器的叶子模块。
type ConditionalOpt struct {
	Name      string
	Predicate func(env IReadOnlyEnvironment) bool
	Option    fx.Option
}

// ConditionalModule 创建一个在第二层与第四层之间计算装配条件的模块（仅限叶子模块）。
func ConditionalModule(name string, pred func(env IReadOnlyEnvironment) bool, opt fx.Option) ConditionalOpt {
	return ConditionalOpt{
		Name:      name,
		Predicate: pred,
		Option:    opt,
	}
}

// AsConfigSourceProvider 将配置中心 SPI 实现包装为 fx group:"ag_conf.providers" 提供者。
func AsConfigSourceProvider(provider any) any {
	return fx.Annotate(
		provider,
		fx.As(new(ag_conf.ConfigSourceProvider)),
		fx.ResultTags(`group:"ag_conf.providers"`),
	)
}

// AsEncryptorFactory 将加密器工厂包装为 fx group:"agcrypto.factories" 提供者。
func AsEncryptorFactory(factory any) any {
	return ag_crypto.AsEncryptorFactory(factory)
}

// AsBootstrapLogger 将自定义 *slog.Logger 构造函数包装为 bootstrap 阶段 6 日志器提供者。
func AsBootstrapLogger(loggerProvider any) any {
	return fx.Annotate(
		loggerProvider,
		fx.ResultTags(`name:"ag_bootstrap_logger"`),
	)
}

// AsLogHandlerProvider 将日志处理器扩展 SPI 实现包装为 fx group:"agslog.providers" 提供者。
func AsLogHandlerProvider(provider any) any {
	return agslog.AsLogHandlerProvider(provider)
}

// Run 使用双容器七阶段模型启动应用并阻塞至收到退出信号；启动或停机失败时记录致命日志并退出进程。
// 会自动合并通过 RegisterModule 登记的模块与本次显式传入的模块。
func Run(modules ...any) {
	if err := RunWithContext(context.Background(), modules...); err != nil {
		log.Fatal(err)
	}
}

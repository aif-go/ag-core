package agslog

import (
	"log/slog"

	"go.uber.org/fx"
)

// ConfigReader 是传递给日志处理器 SPI 的只读配置绑定接口
// （ag.BootstrapBinder 与 ag_conf.IBinder 均天然实现此接口）。
type ConfigReader interface {
	Bind(i any, name ...string) error
}

// LogHandlerProvider 定义外部日志处理器扩展 SPI：
// 插件实现此接口并由框架显式传入 ConfigReader 完成配置绑定，
// 彻底消除对包级全局 ag_conf.Binder 的隐式依赖。
type LogHandlerProvider interface {
	Name() string
	BuildHandlers(r ConfigReader) ([]slog.Handler, error)
}

// AsLogHandlerProvider 将 LogHandlerProvider 实现包装为 fx group:"agslog.providers" 提供者。
func AsLogHandlerProvider(provider any) any {
	return fx.Annotate(
		provider,
		fx.As(new(LogHandlerProvider)),
		fx.ResultTags(`group:"agslog.providers"`),
	)
}

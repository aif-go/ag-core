package agslog

import (
	"fmt"
	"log/slog"

	"github.com/aif-go/ag-core/ag/ag_conf"
	slogmulti "github.com/samber/slog-multi"
	"go.uber.org/fx"
)

type FxInAgSlogBuilderParams struct {
	fx.In

	Props *AgSlogProperties
	// 直接注册的handler
	Handlers  []slog.Handler   `group:"agslog.handler",optional:"true"`
	Handlerss [][]slog.Handler `group:"agslog.handlers",optional:"true"`

	Factorys  []*HandlerFactory   `group:"agslog.factory",optional:"true"`
	Factoryss [][]*HandlerFactory `group:"agslog.factorys",optional:"true"`

	Middlewares []slogmulti.Middleware `group:"agslog.middleware",optional:"true"`

	Providers []LogHandlerProvider `group:"agslog.providers",optional:"true"`
	Binder    ag_conf.IBinder      `optional:"true"`
}

// FxAgSlogBuilderProvide 提供 agslog Builder 及其相关配置/中间件，不包含 FxBuildTopLog。
var FxAgSlogBuilderProvide = fx.Provide(
	BindAgSlogProperties,
	FxBuildAgSlogBuilder,

	NewLevelMwConfig,
	NewLevelMwConfigHelper,
	fx.Annotate(
		NewLevelMiddleware,
		fx.ResultTags(`group:"agslog.middleware"`),
	),
)

var FxAgSlogProvide = fx.Options(
	FxAgSlogBuilderProvide,
	fx.Provide(FxBuildTopLog),
)

// var FxAgSlogMode = fx.Module("ag_log.agslog",
// 	fx.Provide(
// 		BindAgSlogProperties,
// 		FxBuildAgSlogBuilder,
// 		// BuildAgSlog,
// 	),
// )

// FxBuildTopLog 构建顶层slog logger
func FxBuildTopLog(builder *Builder) (*slog.Logger, error) {
	return builder.Build()
}

// FxBuildAgSlogBuilder 构建slog logger builder
func FxBuildAgSlogBuilder(params FxInAgSlogBuilderParams) (*Builder, error) {
	builder := NewBuilder()

	builder.WithProperties(params.Props)

	builder.AddHandlers(params.Handlers)
	builder.AddHandlerss(params.Handlerss)

	builder.AddHandlerFactorys(params.Factorys)
	builder.AddHandlerFactoryss(params.Factoryss)

	// builder.AddHandlerDefs(params.HandlerDefs...)
	builder.AddMiddlewares(params.Middlewares...)

	for _, p := range params.Providers {
		if p == nil {
			continue
		}
		hs, err := p.BuildHandlers(params.Binder)
		if err != nil {
			return nil, fmt.Errorf("agslog provider %q build handlers: %w", p.Name(), err)
		}
		builder.AddHandlers(hs)
	}

	return builder, nil
}

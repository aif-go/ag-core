package server

import (
	"strings"

	"github.com/aif-go/ag-core/ag/ag_conf"
	"github.com/aif-go/ag-core/ag/ag_server"
	"github.com/aif-go/ag-core/contribute/aghertz/metadata"
	ahregistry "github.com/aif-go/ag-core/contribute/aghertz/server/registry"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/app/server/registry"
	"github.com/cloudwego/hertz/pkg/common/config"
	"go.uber.org/fx"
)

// FxAgHertzServerModule 创建HTTP服务，并注册到注册中心
var FxAgHertzServerModule = fx.Module("fx_aghertz_server",
	// 注册中心
	ahregistry.FxHertzRegistyModule,

	fx.Provide(
		// 配置文件
		NewHertzServerProperties,

		// 注入构建HertzServerParam
		FxNewHertzServerConfigParam,
		// Hertz 服务配置选项
		NewFxServerConfigOptionsProvider(BuildHertzServerConfigOption),
		// Hertz 服务配置套件，注入聚合所有配置选项
		FxNewHertsServerConfigSuite,
		// 原始Hertz服务
		NewHertzServerWithSuite,

		// Hertz 服务选项 ServerOption
		NewFxServerOptionsProvider(BuildHertzServerOptions),

		// AgMetadate Hertz 客户端 元数据处理 中间件
		NewFxServerMiddlewareProvider(
			metadata.NewAgHertzServerAgMetadataMiddleware,
		),

		// Hertz 服务配置器
		FxNewServerConfigurator,

		// Ag Hertz服务，包装原始Hertz服务
		NewAGHertzServer,

		fx.Annotate(
			hertzServerWrapper,                  // Hertz服务包装器，将AgHertzServer转换为ag_server.Server
			fx.ResultTags(`group:"ag_servers"`), // 标记为ag_servers组，被ag-app发现以启动
		),
	),
	fx.Invoke(
		func(sc *ServerConfigurator) error {
			return sc.InitHertzServer() // 通过服务配置器初始化Hertz服务
		},
	),
)

func hertzServerWrapper(s *AgHertzServer) ag_server.Server {
	if s == nil || s.hertz == nil {
		return nil
	}
	return s
}

// FxInHertzServerConfigSuiteParam HertzServerSuiteParam 内容注入器
type FxInHertzServerConfigSuiteParam struct {
	fx.In
	Opts []*config.Option `group:"aghertz_server_config_options" ,optional:"true"`
}

// FxNewHertsServerConfigSuite 通过注入器组装Hertz服务配置套件
func FxNewHertsServerConfigSuite(fp FxInHertzServerConfigSuiteParam) ConfigSuite {
	suite := &SimpleSuite{}
	if fp.Opts == nil {
		return suite
	}
	suite.AddPtr(fp.Opts...)
	return suite
}

// FxNewHertzServerParam HertzServerParam 内容注入器
type FxInHertzServerConfigParam struct {
	fx.In
	HertzServerProperties *HertzServerProperties
	Register              registry.Registry         `optional:"true"`
	Routes                []*Route                  `group:"aghertz_route" ,optional:"true"`
	Resolver              ag_conf.IPropertyResolver `optional:"true"`
}

// FxNewHertzServerConfigParam 通过注入器构建 HertzServerParam
func FxNewHertzServerConfigParam(fp FxInHertzServerConfigParam) *HertzServerConfigParam {
	explicitEnable := false
	if fp.Resolver != nil {
		v := strings.TrimSpace(fp.Resolver.GetProperty("hertz.server.enable"))
		explicitEnable = strings.EqualFold(v, "true") || v == "1"
	}
	return &HertzServerConfigParam{
		HertzServerProperties: fp.HertzServerProperties,
		Register:              fp.Register,
		Routes:                fp.Routes,
		ExplicitEnable:        explicitEnable,
	}
}

type FxInServerConfiguratorParam struct {
	fx.In

	Server   *server.Hertz
	Opts     []*ServerOption   `group:"aghertz_server_options" ,optional:"true"`
	Routes   []*Route          `group:"aghertz_route" ,optional:"true"`
	Mws      []Middleware      `group:"aghertz_middleware" ,optional:"true"`
	MwsHFunc []app.HandlerFunc `group:"aghertz_middleware" ,optional:"true"`
}

func FxNewServerConfigurator(fp FxInServerConfiguratorParam) *ServerConfigurator {
	return &ServerConfigurator{
		Server:   fp.Server,
		Opts:     fp.Opts,
		Routes:   fp.Routes,
		Mws:      fp.Mws,
		MwsHFunc: fp.MwsHFunc,
	}
}

// NewFxServerOptionsProvider 为 HertzServerOptions 提供 FX 选项
func NewFxServerOptionsProvider(t any) any {
	return fx.Annotate(
		t,
		fx.ResultTags(`group:"aghertz_server_options"`),
	)
}

// NewFxServerConfigOptionsProvider 为 HertzServerConfigOptions 提供 FX 选项
func NewFxServerConfigOptionsProvider(t any) any {
	return fx.Annotate(
		t,
		fx.ResultTags(`group:"aghertz_server_config_options"`),
	)
}

// NewFxServerRouteProvider 为 Route 提供 FX 选项
func NewFxServerRouteProvider(t any) any {
	return fx.Annotate(
		t,
		fx.ResultTags(`group:"aghertz_route"`),
	)
}

func NewFxServerMiddlewareProvider(t any) any {
	return fx.Annotate(
		t,
		fx.ResultTags(`group:"aghertz_middleware"`),
	)
}

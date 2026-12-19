package aghertz

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/aghertz/client"
	"github.com/aif-go/ag-core/contribute/aghertz/server"
)

// FxAgHertzStagedModule 返回 Hertz 的自动装配模块：
//   - Server：受 hertz.server.enable 控制，且仅当容器内存在注册路由（或显式开启 enable/pprof）时才真正创建并监听端口；
//   - Client：受 hertz.client.enable 控制，纯 fx.Provide 惰性实例化（未注入则零开销）。
func FxAgHertzStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "aghertz",
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"aghertz_server",
				ag.OnPropertyEnabled("hertz.server.enable", true),
				server.FxAgHertzServerModule,
			),
			ag.ConditionalModule(
				"aghertz_client",
				ag.OnPropertyEnabled("hertz.client.enable", true),
				client.FxModuleAgHertzClient,
			),
		},
	}
}

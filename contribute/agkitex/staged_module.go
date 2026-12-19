package agkitex

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agkitex/client"
	"github.com/aif-go/ag-core/contribute/agkitex/server"
)

// FxAgKitexStagedModule 返回 Kitex 的自动装配模块：
//   - Server：受 kitex.server.enable 控制，且仅当容器内存在注册的 Kitex 服务时才创建并监听端口；
//   - Client：受 kitex.client.enable 控制，纯 fx.Provide 惰性实例化（未注入 *KitexClientSuite 则零开销）。
func FxAgKitexStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "agkitex",
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"agkitex_server",
				ag.OnPropertyEnabled("kitex.server.enable", true),
				server.FxKitexServerBaseModule,
			),
			ag.ConditionalModule(
				"agkitex_client",
				ag.OnPropertyEnabled("kitex.client.enable", true),
				client.FxKitexClientBaseModule,
			),
		},
	}
}

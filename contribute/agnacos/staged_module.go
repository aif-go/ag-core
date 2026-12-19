package agnacos

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agnacos/config"
	"go.uber.org/fx"
)

// FxNacosConfigStagedModule 返回接入配置中心 SPI 的双面模块：
//   - Bootstrap 阶段：注册 NacosSourceProvider（当 nacos.config.enable != false 且存在 dataids 时在本地解密后拉取远程配置）
//   - Main 阶段：按 @ConditionalOnProperty 条件装配 FxNacosConfigMode（不要求 dataids 非空，只要 enable != false 且配置了 serveraddr）
//     以及服务发现 FxNacosNamingMode（只要 nacos.naming.enable != false 且配置了 serveraddr）
func FxNacosConfigStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "agnacos",
		Bootstrap: []fx.Option{
			fx.Provide(
				ag.AsConfigSourceProvider(config.NewNacosSourceProvider),
			),
		},
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"agnacos_config",
				ag.AllConditions(
					ag.OnPropertyEnabled("nacos.config.enable", true),
					ag.OnPropertyNotEmpty("nacos.config.serveraddr"),
				),
				FxNacosConfigMode,
			),
			ag.ConditionalModule(
				"agnacos_naming",
				ag.AllConditions(
					ag.OnPropertyEnabled("nacos.naming.enable", true),
					ag.OnPropertyNotEmpty("nacos.naming.serveraddr"),
				),
				FxNacosNamingMode,
			),
		},
	}
}

package agnacos

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agnacos/config"
	"go.uber.org/fx"
)

// FxNacosConfigStagedModule 返回接入配置中心 SPI 的双面模块：
//   - Bootstrap 阶段：注册 NacosSourceProvider（在本地解密后拉取远程配置）
//   - Main 阶段：接入服务发现 FxNacosNamingMode（Watch 由主容器统一激活并复用同一 Nacos 客户端）
func FxNacosConfigStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "agnacos_config",
		Bootstrap: []fx.Option{
			fx.Provide(
				ag.AsConfigSourceProvider(config.NewNacosSourceProvider),
			),
		},
		Main: []fx.Option{
			FxNacosNamingMode,
		},
	}
}

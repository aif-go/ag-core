// Package auto 通过空导入自动向 ag.Run() 注册 Nacos 配置中心与服务发现 StagedModule。
//
// 用法：
//
//	import _ "github.com/aif-go/ag-core/contribute/agnacos/auto"
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agnacos"
)

func init() {
	ag.RegisterModule(agnacos.FxNacosConfigStagedModule())
}

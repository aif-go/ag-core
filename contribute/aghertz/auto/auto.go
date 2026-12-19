// Package auto 通过空导入自动向 ag.Run() 注册 Hertz HTTP Server（按路由与配置条件激活）与 Client（按需惰性激活）模块。
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/aghertz"
)

func init() {
	ag.RegisterModule(aghertz.FxAgHertzStagedModule())
}

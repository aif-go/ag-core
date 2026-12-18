// Package auto 通过空导入自动向 ag.Run() 注册 Hertz HTTP Server 模块。
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/aghertz/server"
)

func init() {
	ag.RegisterModule(server.FxAgHertzServerModule)
}

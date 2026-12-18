// Package auto 通过空导入自动向 ag.Run() 注册 Kitex RPC/gRPC Server 模块。
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agkitex/server"
)

func init() {
	ag.RegisterModule(server.FxKitexServerBaseModule)
}

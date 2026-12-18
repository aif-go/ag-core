package encoding

import (
	"log/slog"

	"github.com/aif-go/ag-core/ag/ag_conf"
	"go.uber.org/fx"
)

// NewGrpcEncodingType 从配置绑定创建 GrpcEncodingType
func NewGrpcEncodingType(binder ag_conf.IBinder) *GrpcEncodingType {
	props := &GrpcEncodingType{}
	if binder != nil {
		_ = binder.Bind(props, GrpcEncodingPropertiesPrefix)
	}
	return props
}

// FxInGrpcEncodingParams fx 注入的 gRPC 编码参数
type FxInGrpcEncodingParams struct {
	fx.In

	EncodingType *GrpcEncodingType `optional:"true"`
	Binder       ag_conf.IBinder   `optional:"true"`
}

// FxGrpcEncodingModule gRPC 压缩编码注册模块。
// 支持直接通过 fx.Supply(&GrpcEncodingType{Encoding: "gzip"}) 注入，
// 也支持在未显式提供 GrpcEncodingType 时从 ag_conf.IBinder (前缀 kitex.grpc) 自动绑定。
var FxGrpcEncodingModule = fx.Invoke(func(params FxInGrpcEncodingParams) {
	t := params.EncodingType
	if t == nil && params.Binder != nil {
		t = NewGrpcEncodingType(params.Binder)
	}
	if t == nil || t.Encoding == "" {
		return
	}
	if err := RegisterEncoding(t.Encoding); err != nil {
		slog.Error("Unknown encoding", "encoding", t.Encoding, "error", err)
	}
})

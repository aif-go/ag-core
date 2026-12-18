package encoding

import (
	"context"
	"fmt"
	"strings"

	"github.com/aif-go/ag-core/contribute/agkitex/encoding/gzip"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/remote"
	kencoding "github.com/cloudwego/kitex/pkg/remote/codec/protobuf/encoding"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/transport"
)

// GrpcEncodingPropertiesPrefix 独立 gRPC 编码配置前缀
const GrpcEncodingPropertiesPrefix = "kitex.grpc"

// GrpcEncodingType gRPC 压缩编码配置
type GrpcEncodingType struct {
	Encoding string `value:"${:}"`
}

// NormalizeEncoding 规范化压缩编码名称（去除首尾空白并统一为小写）
func NormalizeEncoding(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// RegisterEncoding 按名称注册 Kitex gRPC 压缩器。
// 当 name 为空字符串或 "identity" 时不执行注册并返回 nil；
// 当 name 为 "gzip" 时注册内置 gzip 压缩器；
// 若用户已通过 Kitex encoding.RegisterCompressor 注册过同名自定义压缩器，同样视为有效。
func RegisterEncoding(name string) error {
	normalized := NormalizeEncoding(name)
	switch normalized {
	case "", kencoding.Identity:
		return nil
	case gzip.Name:
		gzip.RegisterGzipCompressor()
		return nil
	default:
		if kencoding.GetCompressor(normalized) != nil {
			return nil
		}
		return fmt.Errorf("agkitex encoding: unknown grpc encoding %q", name)
	}
}

// NewClientCompressionMiddleware 创建客户端默认 gRPC 发送压缩中间件。
// 若单次调用已通过 callopt.WithGRPCCompressor 显式指定压缩算法，则优先保留单次调用设置。
func NewClientCompressionMiddleware(encodingName string) endpoint.Middleware {
	normalized := NormalizeEncoding(encodingName)
	if normalized == "" || normalized == kencoding.Identity {
		return func(next endpoint.Endpoint) endpoint.Endpoint {
			return next
		}
	}

	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp interface{}) error {
			ri := rpcinfo.GetRPCInfo(ctx)
			if ri != nil && isGRPCTransport(ri) && remote.GetSendCompressor(ri) == "" {
				remote.SetSendCompressor(ri, normalized)
			}
			return next(ctx, req, resp)
		}
	}
}

func isGRPCTransport(ri rpcinfo.RPCInfo) bool {
	if ri.Config() == nil {
		return false
	}
	tp := ri.Config().TransportProtocol()
	return tp&(transport.GRPC|transport.GRPCStreaming) != 0
}

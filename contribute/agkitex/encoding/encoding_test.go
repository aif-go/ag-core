package encoding

import (
	"context"
	"io"
	"testing"

	"github.com/aif-go/ag-core/ag/ag_conf"
	"github.com/aif-go/ag-core/contribute/agkitex/encoding/gzip"
	"github.com/cloudwego/kitex/pkg/remote"
	kencoding "github.com/cloudwego/kitex/pkg/remote/codec/protobuf/encoding"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/transport"
	"go.uber.org/fx"
)

type dummyCustomCompressor struct{}

func (dummyCustomCompressor) Compress(w io.Writer) (io.WriteCloser, error) { return nil, nil }
func (dummyCustomCompressor) Decompress(r io.Reader) (io.Reader, error)    { return r, nil }
func (dummyCustomCompressor) Name() string                                 { return "custom-dummy" }

func TestRegisterEncoding(t *testing.T) {
	if err := RegisterEncoding(""); err != nil {
		t.Fatalf("expected empty encoding to succeed, got %v", err)
	}
	if err := RegisterEncoding("identity"); err != nil {
		t.Fatalf("expected identity encoding to succeed, got %v", err)
	}
	if err := RegisterEncoding("  GZIP "); err != nil {
		t.Fatalf("expected case-insensitive gzip encoding to succeed, got %v", err)
	}
	if kencoding.GetCompressor(gzip.Name) == nil {
		t.Fatalf("expected gzip compressor to be registered")
	}

	kencoding.RegisterCompressor(dummyCustomCompressor{})
	if err := RegisterEncoding("custom-dummy"); err != nil {
		t.Fatalf("expected pre-registered custom compressor to succeed, got %v", err)
	}

	if err := RegisterEncoding("nonexistent-codec"); err == nil {
		t.Fatalf("expected error for unknown encoding")
	}
}

func TestNewClientCompressionMiddleware(t *testing.T) {
	mw := NewClientCompressionMiddleware("GZIP")

	newGRPCContext := func(tp transport.Protocol, preset string) (context.Context, rpcinfo.RPCInfo) {
		cfg := rpcinfo.NewRPCConfig()
		rpcinfo.AsMutableRPCConfig(cfg).SetTransportProtocol(tp)
		inv := rpcinfo.NewInvocation("TestService", "Echo")
		ri := rpcinfo.NewRPCInfo(nil, nil, inv, cfg, rpcinfo.NewRPCStats())
		if preset != "" {
			remote.SetSendCompressor(ri, preset)
		}
		return rpcinfo.NewCtxWithRPCInfo(context.Background(), ri), ri
	}

	// 1. Default sets gzip when transport is gRPC and no callopt override is set.
	ctx, ri := newGRPCContext(transport.GRPC, "")
	err := mw(func(ctx context.Context, req, resp interface{}) error { return nil })(ctx, nil, nil)
	if err != nil {
		t.Fatalf("unexpected middleware error: %v", err)
	}
	if got := remote.GetSendCompressor(ri); got != gzip.Name {
		t.Fatalf("expected send compressor %q, got %q", gzip.Name, got)
	}

	// 2. Explicit per-call compressor (e.g. callopt.WithGRPCCompressor("identity")) is preserved.
	ctxOverride, riOverride := newGRPCContext(transport.GRPC, kencoding.Identity)
	_ = mw(func(ctx context.Context, req, resp interface{}) error { return nil })(ctxOverride, nil, nil)
	if got := remote.GetSendCompressor(riOverride); got != kencoding.Identity {
		t.Fatalf("expected per-call compressor %q to be preserved, got %q", kencoding.Identity, got)
	}

	// 3. Non-gRPC transport is untouched.
	ctxThrift, riThrift := newGRPCContext(transport.TTHeader, "")
	_ = mw(func(ctx context.Context, req, resp interface{}) error { return nil })(ctxThrift, nil, nil)
	if got := remote.GetSendCompressor(riThrift); got != "" {
		t.Fatalf("expected non-gRPC transport to have empty send compressor, got %q", got)
	}
}

func TestFxGrpcEncodingModule_WithSuppliedType(t *testing.T) {
	app := fx.New(
		fx.NopLogger,
		fx.Supply(&GrpcEncodingType{Encoding: gzip.Name}),
		FxGrpcEncodingModule,
	)
	if err := app.Start(context.Background()); err != nil {
		t.Fatalf("fx app start failed: %v", err)
	}
	defer func() { _ = app.Stop(context.Background()) }()

	if kencoding.GetCompressor(gzip.Name) == nil {
		t.Fatalf("expected gzip compressor to be registered via FxGrpcEncodingModule")
	}
}

func TestFxGrpcEncodingModule_WithBinder(t *testing.T) {
	ps := &ag_conf.MapPropertySource{
		NamedPropertySource: ag_conf.NamedPropertySource{Name: "test"},
		Source: map[string]any{
			"kitex.grpc.encoding": "gzip",
		},
	}
	env, err := ag_conf.NewStandardEnvironment()
	if err != nil {
		t.Fatalf("NewStandardEnvironment error: %v", err)
	}
	env.GetPropertySources().AddFirst(ps)
	var binder ag_conf.IBinder = ag_conf.NewConfigurationPropertiesBinder(env)

	app := fx.New(
		fx.NopLogger,
		fx.Supply(fx.Annotate(binder, fx.As(new(ag_conf.IBinder)))),
		FxGrpcEncodingModule,
	)
	if err := app.Start(context.Background()); err != nil {
		t.Fatalf("fx app start failed: %v", err)
	}
	defer func() { _ = app.Stop(context.Background()) }()

	if kencoding.GetCompressor(gzip.Name) == nil {
		t.Fatalf("expected gzip compressor to be registered via IBinder")
	}
}

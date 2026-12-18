package client_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag/ag_conf"
	agclient "github.com/aif-go/ag-core/contribute/agkitex/client"
	"github.com/aif-go/ag-core/contribute/agkitex/encoding/gzip"
	agserver "github.com/aif-go/ag-core/contribute/agkitex/server"
	kclient "github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/cloudwego/kitex/pkg/endpoint"
	"github.com/cloudwego/kitex/pkg/remote"
	kencoding "github.com/cloudwego/kitex/pkg/remote/codec/protobuf/encoding"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/pkg/serviceinfo"
	"github.com/cloudwego/kitex/pkg/streaming"
	kserver "github.com/cloudwego/kitex/server"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func newTestBinder(t *testing.T, props map[string]any) ag_conf.IBinder {
	t.Helper()
	ps := &ag_conf.MapPropertySource{
		NamedPropertySource: ag_conf.NamedPropertySource{Name: "test"},
		Source:              props,
	}
	env, err := ag_conf.NewStandardEnvironment()
	if err != nil {
		t.Fatalf("NewStandardEnvironment failed: %v", err)
	}
	env.GetPropertySources().AddFirst(ps)
	return ag_conf.NewConfigurationPropertiesBinder(env)
}

func TestConfigBindingAndValidation(t *testing.T) {
	binder := newTestBinder(t, map[string]any{
		"kitex.server.port":          "19090",
		"kitex.server.grpc.enable":   "true",
		"kitex.server.grpc.encoding": "gzip",
		"kitex.client.grpc.encoding": "gzip",
	})

	svrProps := agserver.NewKitexServerProperties(binder)
	if svrProps.Grpc.Encoding != "gzip" {
		t.Fatalf("expected server Grpc.Encoding=%q, got %q", "gzip", svrProps.Grpc.Encoding)
	}

	cliCfg := agclient.InitKitexClientConfig(binder)
	if cliCfg.Grpc.Encoding != "gzip" {
		t.Fatalf("expected client Grpc.Encoding=%q, got %q", "gzip", cliCfg.Grpc.Encoding)
	}

	// Unknown encoding on server should return wrapped error.
	badSvrProps := *svrProps
	badSvrProps.Grpc.Encoding = "unknown-compressor"
	svrBuilder := &agserver.KitexServerSuiteBuilder{Properties: &badSvrProps}
	if _, err := svrBuilder.BuildServerSuite(); err == nil {
		t.Fatalf("expected error from BuildServerSuite for unknown encoding")
	}

	// Unknown encoding on client should return wrapped error.
	badCliCfg := *cliCfg
	badCliCfg.Grpc.Encoding = "unknown-compressor"
	cliBuilder := &agclient.KitexSuiteBuilder{Config: &badCliCfg}
	if _, err := cliBuilder.BuildSuite(); err == nil {
		t.Fatalf("expected error from BuildSuite for unknown encoding")
	}
}

type echoService interface {
	Echo(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error)
}

type echoHandler struct{}

func (echoHandler) Echo(_ context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
	return wrapperspb.String("reply:" + req.GetValue()), nil
}

type echoArgs struct {
	Req *wrapperspb.StringValue
}

func (a *echoArgs) GetFirstArgument() interface{} { return a.Req }

func (a *echoArgs) Marshal(out []byte) ([]byte, error) {
	if a.Req == nil {
		return out, nil
	}
	return proto.Marshal(a.Req)
}

func (a *echoArgs) Unmarshal(in []byte) error {
	msg := new(wrapperspb.StringValue)
	if err := proto.Unmarshal(in, msg); err != nil {
		return err
	}
	a.Req = msg
	return nil
}

type echoResult struct {
	Success *wrapperspb.StringValue
}

func (r *echoResult) GetResult() interface{} { return r.Success }

func (r *echoResult) SetSuccess(x interface{}) {
	r.Success, _ = x.(*wrapperspb.StringValue)
}

func (r *echoResult) Marshal(out []byte) ([]byte, error) {
	if r.Success == nil {
		return out, nil
	}
	return proto.Marshal(r.Success)
}

func (r *echoResult) Unmarshal(in []byte) error {
	msg := new(wrapperspb.StringValue)
	if err := proto.Unmarshal(in, msg); err != nil {
		return err
	}
	r.Success = msg
	return nil
}

func newEchoServiceInfo() *serviceinfo.ServiceInfo {
	methods := map[string]serviceinfo.MethodInfo{
		"Echo": serviceinfo.NewMethodInfo(
			func(ctx context.Context, handler, arg, result interface{}) error {
				s, ok := arg.(*streaming.Args)
				if !ok {
					return errors.New("invalid streaming args")
				}
				req := new(wrapperspb.StringValue)
				if err := s.Stream.RecvMsg(req); err != nil {
					return err
				}
				resp, err := handler.(echoService).Echo(ctx, req)
				if err != nil {
					return err
				}
				return s.Stream.SendMsg(resp)
			},
			func() interface{} { return &echoArgs{Req: new(wrapperspb.StringValue)} },
			func() interface{} { return &echoResult{Success: new(wrapperspb.StringValue)} },
			false,
			serviceinfo.WithStreamingMode(serviceinfo.StreamingUnary),
		),
	}
	return &serviceinfo.ServiceInfo{
		ServiceName:  "EchoService",
		HandlerType:  (*echoService)(nil),
		Methods:      methods,
		PayloadCodec: serviceinfo.Protobuf,
		Extra: map[string]interface{}{
			"PackageName": "test",
		},
	}
}

func reserveLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve loopback port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func waitForTCPServer(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for kitex server at %s", addr)
}

func TestEndToEndGRPCGzipCompression(t *testing.T) {
	port := reserveLoopbackPort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)

	binder := newTestBinder(t, map[string]any{
		"kitex.server.host":          "127.0.0.1",
		"kitex.server.port":          fmt.Sprintf("%d", port),
		"kitex.server.serviceName":   "echo-grpc-test",
		"kitex.server.grpc.enable":   "true",
		"kitex.server.grpc.encoding": "gzip",
		"kitex.client.transportType": "grpc",
		"kitex.client.grpc.encoding": "gzip",
	})

	var lastServerRecvEncoding atomic.Value
	svrInspectMW := func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp interface{}) error {
			if ri := rpcinfo.GetRPCInfo(ctx); ri != nil {
				lastServerRecvEncoding.Store(remote.GetRecvCompressor(ri))
			}
			return next(ctx, req, resp)
		}
	}

	svrProps := agserver.NewKitexServerProperties(binder)
	svrSuite, err := (&agserver.KitexServerSuiteBuilder{
		Properties:  svrProps,
		Middlewares: []endpoint.Middleware{svrInspectMW},
	}).BuildServerSuite()
	if err != nil {
		t.Fatalf("BuildServerSuite failed: %v", err)
	}

	svr := kserver.NewServer(kserver.WithSuite(svrSuite))
	if err := svr.RegisterService(newEchoServiceInfo(), &echoHandler{}); err != nil {
		t.Fatalf("RegisterService failed: %v", err)
	}

	svrErrCh := make(chan error, 1)
	go func() {
		svrErrCh <- svr.Run()
	}()
	t.Cleanup(func() {
		_ = svr.Stop()
	})
	waitForTCPServer(t, addr)

	var lastClientSendEncoding atomic.Value
	var lastClientRecvEncoding atomic.Value
	cliInspectMW := func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, req, resp interface{}) error {
			err := next(ctx, req, resp)
			if ri := rpcinfo.GetRPCInfo(ctx); ri != nil {
				lastClientSendEncoding.Store(remote.GetSendCompressor(ri))
				lastClientRecvEncoding.Store(remote.GetRecvCompressor(ri))
			}
			return err
		}
	}

	cliCfg := agclient.InitKitexClientConfig(binder)
	cliSuite, err := (&agclient.KitexSuiteBuilder{
		Config:     cliCfg,
		Middleware: []endpoint.Middleware{cliInspectMW},
	}).BuildSuite()
	if err != nil {
		t.Fatalf("BuildSuite failed: %v", err)
	}

	cli, err := kclient.NewClient(
		newEchoServiceInfo(),
		kclient.WithDestService("echo-grpc-test"),
		kclient.WithSuite(cliSuite),
		kclient.WithHostPorts(addr),
	)
	if err != nil {
		t.Fatalf("kclient.NewClient failed: %v", err)
	}

	// 1. Default call without callopt should automatically use gzip compression end-to-end.
	msg := strings.Repeat("agkitex-e2e-gzip-payload-", 40)
	args := &echoArgs{Req: wrapperspb.String(msg)}
	res := &echoResult{}
	if err := cli.Call(context.Background(), "Echo", args, res); err != nil {
		t.Fatalf("RPC Call failed: %v", err)
	}
	if got := res.Success.GetValue(); got != "reply:"+msg {
		t.Fatalf("unexpected RPC response: %q", got)
	}
	if got, _ := lastClientSendEncoding.Load().(string); got != gzip.Name {
		t.Fatalf("expected client default send encoding %q, got %q", gzip.Name, got)
	}
	if got, _ := lastServerRecvEncoding.Load().(string); got != gzip.Name {
		t.Fatalf("expected server to receive %q compressed request, got %q", gzip.Name, got)
	}
	if got, _ := lastClientRecvEncoding.Load().(string); got != gzip.Name {
		t.Fatalf("expected server response to be compressed with %q, got %q", gzip.Name, got)
	}

	// 2. Per-call callopt.WithGRPCCompressor("identity") should override the client default.
	ctxIdentity := kclient.NewCtxWithCallOptions(
		context.Background(),
		[]callopt.Option{callopt.WithGRPCCompressor(kencoding.Identity)},
	)
	resIdentity := &echoResult{}
	if err := cli.Call(ctxIdentity, "Echo", args, resIdentity); err != nil {
		t.Fatalf("RPC Call with identity callopt failed: %v", err)
	}
	if got := resIdentity.Success.GetValue(); got != "reply:"+msg {
		t.Fatalf("unexpected RPC response for identity callopt: %q", got)
	}
	if got, _ := lastClientSendEncoding.Load().(string); got != kencoding.Identity {
		t.Fatalf("expected per-call send encoding %q, got %q", kencoding.Identity, got)
	}
	if got, _ := lastServerRecvEncoding.Load().(string); got != kencoding.Identity {
		t.Fatalf("expected server recv encoding %q for identity callopt, got %q", kencoding.Identity, got)
	}
}

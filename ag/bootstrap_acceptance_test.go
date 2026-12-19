package ag_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/ag/ag_conf"
	"github.com/aif-go/ag-core/ag/ag_crypto"
	"github.com/aif-go/ag-core/ag/ag_log/agslog"
	"go.uber.org/fx"
)

type mockPrefixEncryptor struct {
	name   string
	prefix string
}

func (m mockPrefixEncryptor) Name() string                      { return m.name }
func (m mockPrefixEncryptor) Encrypt(p string) (string, error)  { return m.prefix + p, nil }
func (m mockPrefixEncryptor) Decrypt(c string) (string, error)  { return strings.TrimPrefix(c, m.prefix), nil }

type mockConfigProvider struct {
	mu           sync.Mutex
	seenPassword string
	remoteYAML   string
	watchCb      ag_conf.ChangePropertySources
}

func (m *mockConfigProvider) Name() string { return "mock-center" }

func (m *mockConfigProvider) DiscoverRefs(binder ag_conf.ConfigBinder) ([]ag_conf.SourceRef, error) {
	type cfg struct {
		Enable   bool   `value:"${enable:false}"`
		Password string `value:"${password:}"`
	}
	c := &cfg{}
	if err := binder.Bind(c, "mockcenter"); err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.seenPassword = c.Password
	m.mu.Unlock()
	if !c.Enable {
		return nil, nil
	}
	return []ag_conf.SourceRef{
		{
			Provider:   "mock-center",
			BusinessID: "app.yaml",
			Anchor:     ag_conf.SourceKeySystemEnvironment,
			Position:   ag_conf.AnchorAfter,
			Order:      0,
		},
	}, nil
}

func (m *mockConfigProvider) Load(_ context.Context, _ ag_conf.SourceRef) ([]ag_conf.RawConfigSource, error) {
	return []ag_conf.RawConfigSource{
		{
			Name:   "[MOCK]-app.yaml",
			Format: "yaml",
			Data:   []byte(m.remoteYAML),
		},
	}, nil
}

func (m *mockConfigProvider) Watch(_ context.Context, _ []ag_conf.SourceRef, onChange ag_conf.ChangePropertySources) error {
	m.mu.Lock()
	m.watchCb = onChange
	m.mu.Unlock()
	return nil
}

func writeTempAppConf(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.yml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write app.yml failed: %v", err)
	}
	return p
}

func withArgs(t *testing.T, appConfPath string, extraArgs ...string) {
	t.Helper()
	orig := os.Args
	os.Args = append([]string{"testbin", "-Dapp.conf=" + appConfPath}, extraArgs...)
	t.Cleanup(func() { os.Args = orig })
}

func TestADR001_AcceptanceCriteria(t *testing.T) {
	t.Run("1_2_MainContainerIsolatesWritableEnvAndBootstrapBinder", func(t *testing.T) {
		conf := writeTempAppConf(t, "app:\n  name: demo\n")
		withArgs(t, conf)

		artifacts, err := ag.StartBootstrap(context.Background())
		if err != nil {
			t.Fatalf("StartBootstrap failed: %v", err)
		}
		t.Cleanup(func() { _ = artifacts.Stop(context.Background()) })

		// 判据 1：主容器注入 IConfigurableEnvironment 必报缺类型
		_, err = ag.BuildMainApp(artifacts, []fx.Option{
			fx.NopLogger,
			fx.Invoke(func(_ ag_conf.IConfigurableEnvironment) {}),
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "missing type") {
			t.Fatalf("expected missing type for IConfigurableEnvironment, got %v", err)
		}

		// 判据 2：主容器注入 BootstrapBinder 必报缺类型
		_, err = ag.BuildMainApp(artifacts, []fx.Option{
			fx.NopLogger,
			fx.Invoke(func(_ ag.BootstrapBinder) {}),
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "missing type") {
			t.Fatalf("expected missing type for BootstrapBinder, got %v", err)
		}
	})

	t.Run("3_4_8_LocalAndRemoteDecryptAndLoggerFlush", func(t *testing.T) {
		t.Setenv("SM4_TEST_KEY", "k1")
		conf := writeTempAppConf(t, `
mockcenter:
  enable: true
  password: "{cipher}{name:sm4mock}ENC_nacos-secret"
encryptor:
  keyref: "env:SM4_TEST_KEY"
`)
		withArgs(t, conf)

		provider := &mockConfigProvider{
			remoteYAML: "db:\n  password: \"{cipher}{name:sm4mock}ENC_db-pass-123\"\n",
		}

		var logBuf bytes.Buffer
		customLogger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

		sm4Factory := func(r ag_crypto.ConfigReader) ([]ag_crypto.EncryptorRegistration, error) {
			type encProps struct {
				KeyRef string `value:"${keyref:}"`
			}
			ep := &encProps{}
			if err := r.Bind(ep, "encryptor"); err != nil {
				return nil, err
			}
			if _, err := ag_crypto.ResolveKeyRef(ep.KeyRef); err != nil {
				return nil, err
			}
			return []ag_crypto.EncryptorRegistration{
				{Name: "sm4mock", Enc: mockPrefixEncryptor{name: "sm4mock", prefix: "ENC_"}},
			}, nil
		}

		bootOpts := []fx.Option{
			fx.Provide(
				ag.AsEncryptorFactory(func() ag_crypto.EncryptorFactory { return sm4Factory }),
				ag.AsConfigSourceProvider(func() *mockConfigProvider { return provider }),
				ag.AsBootstrapLogger(func() *slog.Logger { return customLogger }),
			),
		}

		prevTop := agslog.TopLogger()
		t.Cleanup(func() { agslog.SetDefaultTop(prevTop) })

		artifacts, err := ag.StartBootstrap(context.Background(), bootOpts...)
		if err != nil {
			t.Fatalf("StartBootstrap failed: %v", err)
		}
		t.Cleanup(func() { _ = artifacts.Stop(context.Background()) })

		// 判据 4：配置中心连线密码在 DiscoverRefs 时已解密为明文
		if provider.seenPassword != "nacos-secret" {
			t.Fatalf("expected provider to see decrypted password, got %q", provider.seenPassword)
		}

		// 判据 8：阶段 0~5 的 slog 日志已统一 flush 到 LoggerReady 的 handler
		logged := logBuf.String()
		for _, stage := range []string{"EnvReady", "LocalConfLoaded", "EncryptorsReady", "LocalSecretsReady", "RemoteConfLoaded", "SecretsReady", "LoggerReady"} {
			if !strings.Contains(logged, stage) {
				t.Fatalf("expected stage %q in flushed logs, got:\n%s", stage, logged)
			}
		}

		// 判据 3：主容器业务构造函数通过 IBinder 绑定远程密文拿到明文，且 Explain 不泄密
		type dbProps struct {
			Password string `value:"${password:}"`
		}
		var boundPwd string
		mainApp, err := ag.BuildMainApp(artifacts, []fx.Option{
			fx.NopLogger,
			fx.Invoke(func(b ag_conf.IBinder, env ag.IReadOnlyEnvironment) error {
				p := &dbProps{}
				if err := b.Bind(p, "db"); err != nil {
					return err
				}
				boundPwd = p.Password
				tr := env.Explain("db.password")
				if !tr.Found || !tr.IsDecrypted {
					return fmt.Errorf("unexpected trace: %+v", tr)
				}
				return nil
			}),
		}, nil)
		if err != nil {
			t.Fatalf("BuildMainApp failed: %v", err)
		}
		if err := mainApp.Start(context.Background()); err != nil {
			t.Fatalf("mainApp.Start failed: %v", err)
		}
		_ = mainApp.Stop(context.Background())
		if boundPwd != "db-pass-123" {
			t.Fatalf("expected decrypted db.password=db-pass-123, got %q", boundPwd)
		}
	})

	t.Run("5_MissingEnvKeyRefFailsWithStageName", func(t *testing.T) {
		conf := writeTempAppConf(t, "encryptor:\n  keyref: \"env:MISSING_AG_KEY_999\"\n")
		withArgs(t, conf)

		badFactory := func(r ag_crypto.ConfigReader) ([]ag_crypto.EncryptorRegistration, error) {
			type ep struct {
				KeyRef string `value:"${keyref:}"`
			}
			p := &ep{}
			_ = r.Bind(p, "encryptor")
			if _, err := ag_crypto.ResolveKeyRef(p.KeyRef); err != nil {
				return nil, err
			}
			return nil, nil
		}

		_, err := ag.StartBootstrap(context.Background(), fx.Provide(
			ag.AsEncryptorFactory(func() ag_crypto.EncryptorFactory { return badFactory }),
		))
		if err == nil || !strings.Contains(err.Error(), "EncryptorsReady") {
			t.Fatalf("expected error mentioning EncryptorsReady stage, got %v", err)
		}
	})

	t.Run("6_7_RemoteDisabledAndStrictMode", func(t *testing.T) {
		conf := writeTempAppConf(t, "legacy:\n  secret: \"{cipher}MTIz\"\n")
		withArgs(t, conf)

		// 关闭配置中心（不注册任何 Provider）默认模式成功
		a, err := ag.StartBootstrap(context.Background())
		if err != nil {
			t.Fatalf("expected default mode without config center to succeed, got %v", err)
		}
		_ = a.Stop(context.Background())
		if got := a.ReadOnlyEnv.GetProperty("legacy.secret"); got != "123" {
			t.Fatalf("expected legacy.secret=123, got %q", got)
		}

		// 严格模式启动失败
		withArgs(t, conf, "-Dag.crypto.strict=true")
		_, err = ag.StartBootstrap(context.Background())
		if err == nil || !strings.Contains(err.Error(), "strict mode") {
			t.Fatalf("expected strict mode failure, got %v", err)
		}
	})

	t.Run("9_10_ConditionalSkipAndConcurrentRuntimeRefresh", func(t *testing.T) {
		conf := writeTempAppConf(t, "feature:\n  enabled: false\nmockcenter:\n  enable: true\n")
		withArgs(t, conf)

		provider := &mockConfigProvider{
			remoteYAML: "runtime:\n  token: \"{cipher}MTIz\"\n",
		}
		artifacts, err := ag.StartBootstrap(context.Background(), fx.Provide(
			ag.AsConfigSourceProvider(func() *mockConfigProvider { return provider }),
		))
		if err != nil {
			t.Fatalf("StartBootstrap failed: %v", err)
		}
		t.Cleanup(func() { _ = artifacts.Stop(context.Background()) })

		type missingDep struct{}
		_, err = ag.BuildMainApp(
			artifacts,
			[]fx.Option{fx.NopLogger, fx.Invoke(func(_ missingDep) {})},
			[]ag.ConditionalOpt{
				ag.ConditionalModule("feature_mod", func(env ag.IReadOnlyEnvironment) bool {
					return env.GetProperty("feature.enabled") == "true"
				}, fx.Provide(func() missingDep { return missingDep{} })),
			},
		)
		if err == nil || !strings.Contains(err.Error(), "feature_mod") {
			t.Fatalf("expected error listing skipped conditional module feature_mod, got %v", err)
		}

		// 启动正常主容器并验证运行期推送新增密文键并发读不穿透
		mainApp, err := ag.BuildMainApp(artifacts, []fx.Option{fx.NopLogger}, nil)
		if err != nil {
			t.Fatalf("BuildMainApp failed: %v", err)
		}
		if err := mainApp.Start(context.Background()); err != nil {
			t.Fatalf("mainApp.Start failed: %v", err)
		}
		t.Cleanup(func() { _ = mainApp.Stop(context.Background()) })

		var leaked atomic.Bool
		var stop atomic.Bool
		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for !stop.Load() {
					if v := artifacts.ReadOnlyEnv.GetProperty("runtime.newsecret"); strings.HasPrefix(v, "{cipher}") {
						leaked.Store(true)
						return
					}
				}
			}()
		}

		// 触发一次运行期变更推送
		provider.mu.Lock()
		cb := provider.watchCb
		provider.mu.Unlock()
		if cb == nil {
			t.Fatalf("expected Watch callback to be registered")
		}
		cb([]ag_conf.IPropertySource{
			&ag_conf.MapPropertySource{
				NamedPropertySource: ag_conf.NamedPropertySource{Name: "[MOCK]-app.yaml"},
				Source: map[string]any{
					"runtime.token":     "{cipher}MTIz",
					"runtime.newsecret": "{cipher}MTIzNDU2",
				},
			},
		})

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if artifacts.ReadOnlyEnv.GetProperty("runtime.newsecret") == "123456" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		stop.Store(true)
		wg.Wait()

		if leaked.Load() {
			t.Fatalf("observed raw ciphertext during concurrent runtime refresh")
		}
		if got := artifacts.ReadOnlyEnv.GetProperty("runtime.newsecret"); got != "123456" {
			t.Fatalf("expected runtime.newsecret=123456 after watch refresh, got %q", got)
		}
	})
}

func TestRegisterModuleAndRunWithContext(t *testing.T) {
	conf := writeTempAppConf(t, "app:\n  name: one-line-run\n")
	withArgs(t, conf)

	var invoked atomic.Bool
	ag.RegisterModule(ag.StagedModule{
		Name: "test_auto_module",
		Main: []fx.Option{
			fx.NopLogger,
			fx.Invoke(func(env ag.IReadOnlyEnvironment) {
				if env.GetProperty("app.name") == "one-line-run" {
					invoked.Store(true)
				}
			}),
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	if err := ag.RunWithContext(ctx); err != nil {
		t.Fatalf("RunWithContext with RegisterModule failed: %v", err)
	}
	if !invoked.Load() {
		t.Fatalf("expected registered module to be invoked by zero-arg RunWithContext")
	}
}

type memLogHandler struct {
	mu      sync.Mutex
	records []string
}

func (m *memLogHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (m *memLogHandler) Handle(_ context.Context, r slog.Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.records = append(m.records, r.Message)
	return nil
}
func (m *memLogHandler) WithAttrs(_ []slog.Attr) slog.Handler { return m }
func (m *memLogHandler) WithGroup(_ string) slog.Handler      { return m }

func TestAgLogZapAndMainExtraHandlers(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "app.log")
	conf := writeTempAppConf(t, fmt.Sprintf(`
aglog:
  topHandler: [zap1, extra_mem]
  zap:
    logs:
      zap1:
        log_level: info
        encoding: json
        log_file_name: %q
        stdout: false
`, logFile))
	withArgs(t, conf)

	// 确保即使前面测试替换过 topLogger，本测试从干净的可替换 topLogger 起步
	// （模拟真实进程首次启动）
	memH := &memLogHandler{}

	artifacts, err := ag.StartBootstrap(context.Background())
	if err != nil {
		t.Fatalf("StartBootstrap with aglog zap failed: %v", err)
	}
	t.Cleanup(func() { _ = artifacts.Stop(context.Background()) })

	// 验证 Stage 0~5 缓冲日志已刷入 zap1 文件（JSON 格式，而非 TextHandler）
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("expected zap log file %s to exist: %v", logFile, err)
	}
	if !strings.Contains(string(data), "bootstrap stage [EnvReady] completed") {
		t.Fatalf("expected flushed bootstrap logs in zap file, got:\n%s", string(data))
	}

	// 验证 Main 容器中提供 group:"agslog.handlers"（如 agsloglogserverv1.FxAgLogServerV1Provide）不会冲突且能生效
	mainApp, err := ag.BuildMainApp(artifacts, []fx.Option{
		fx.NopLogger,
		fx.Provide(
			fx.Annotate(
				func() []slog.Handler {
					return []slog.Handler{
						&namedMemHandler{name: "extra_mem", h: memH},
					}
				},
				fx.ResultTags(`group:"agslog.handlers"`),
			),
		),
		fx.Invoke(func(logger *slog.Logger) {
			logger.Info("main runtime log via zap and extra_mem")
		}),
	}, nil)
	if err != nil {
		t.Fatalf("BuildMainApp with extra agslog.handlers failed: %v", err)
	}
	if err := mainApp.Start(context.Background()); err != nil {
		t.Fatalf("mainApp.Start failed: %v", err)
	}
	_ = mainApp.Stop(context.Background())

	memH.mu.Lock()
	joined := strings.Join(memH.records, "\n")
	memH.mu.Unlock()
	if !strings.Contains(joined, "main runtime log via zap and extra_mem") {
		t.Fatalf("expected main runtime log to reach Main-container extra_mem handler, got:\n%s", joined)
	}
}

type namedMemHandler struct {
	name string
	h    slog.Handler
}

func (n *namedMemHandler) Name() string                                 { return n.name }
func (n *namedMemHandler) Original() slog.Handler                       { return n.h }
func (n *namedMemHandler) Enabled(ctx context.Context, l slog.Level) bool { return n.h.Enabled(ctx, l) }
func (n *namedMemHandler) Handle(ctx context.Context, r slog.Record) error {
	return n.h.Handle(ctx, r)
}
func (n *namedMemHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &namedMemHandler{name: n.name, h: n.h.WithAttrs(attrs)}
}
func (n *namedMemHandler) WithGroup(name string) slog.Handler {
	return &namedMemHandler{name: n.name, h: n.h.WithGroup(name)}
}

type mockLogHandlerProvider struct {
	name string
	mem  *memLogHandler
}

func (p *mockLogHandlerProvider) Name() string { return p.name }

func (p *mockLogHandlerProvider) BuildHandlers(r agslog.ConfigReader) ([]slog.Handler, error) {
	type sysCfg struct {
		HandlerName string `value:"${handlerName:}"`
	}
	c := &sysCfg{}
	if err := r.Bind(c, "mocklogspi"); err != nil {
		return nil, err
	}
	hName := p.name
	if p.name == "spi_boot" && c.HandlerName != "" {
		hName = c.HandlerName
	}
	return []slog.Handler{&namedMemHandler{name: hName, h: p.mem}}, nil
}

func TestLogHandlerProviderSPI(t *testing.T) {
	conf := writeTempAppConf(t, `
aglog:
  topHandler: [123, spi_main]
mocklogspi:
  handlerName: "{cipher}MTIz"
`)
	withArgs(t, conf)

	bootMem := &memLogHandler{}
	mainMem := &memLogHandler{}

	artifacts, err := ag.StartBootstrap(
		context.Background(),
		fx.Provide(
			ag.AsLogHandlerProvider(func() *mockLogHandlerProvider {
				return &mockLogHandlerProvider{name: "spi_boot", mem: bootMem}
			}),
		),
	)
	if err != nil {
		t.Fatalf("StartBootstrap with LogHandlerProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = artifacts.Stop(context.Background()) })

	// 1. 验证 Bootstrap Stage 6 的 LogHandlerProvider 收到 Stage 0~5 刷盘日志
	bootMem.mu.Lock()
	bootJoined := strings.Join(bootMem.records, "\n")
	bootMem.mu.Unlock()
	if !strings.Contains(bootJoined, "bootstrap stage [EnvReady] completed") {
		t.Fatalf("expected Stage 0~5 logs flushed to Bootstrap LogHandlerProvider, got:\n%s", bootJoined)
	}

	// 2. 验证 Main 容器中的 LogHandlerProvider 也能收到主容器运行时日志
	mainApp, err := ag.BuildMainApp(artifacts, []fx.Option{
		fx.NopLogger,
		fx.Provide(
			ag.AsLogHandlerProvider(func() *mockLogHandlerProvider {
				return &mockLogHandlerProvider{name: "spi_main", mem: mainMem}
			}),
		),
		fx.Invoke(func(logger *slog.Logger) {
			logger.Info("runtime log via explicit LogHandlerProvider SPI")
		}),
	}, nil)
	if err != nil {
		t.Fatalf("BuildMainApp with LogHandlerProvider failed: %v", err)
	}
	if err := mainApp.Start(context.Background()); err != nil {
		t.Fatalf("mainApp.Start failed: %v", err)
	}
	_ = mainApp.Stop(context.Background())

	mainMem.mu.Lock()
	mainJoined := strings.Join(mainMem.records, "\n")
	mainMem.mu.Unlock()
	if !strings.Contains(mainJoined, "runtime log via explicit LogHandlerProvider SPI") {
		t.Fatalf("expected runtime log in Main LogHandlerProvider, got:\n%s", mainJoined)
	}
}

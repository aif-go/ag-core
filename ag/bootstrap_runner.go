package ag

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/aif-go/ag-core/ag/ag_app"
	"github.com/aif-go/ag-core/ag/ag_conf"
	"github.com/aif-go/ag-core/ag/ag_crypto"
	"github.com/aif-go/ag-core/ag/ag_log"
	"github.com/aif-go/ag-core/ag/ag_log/agslog"
	"github.com/aif-go/ag-core/ag/ag_server"
	"github.com/aif-go/ag-core/ag/ag_service"
	"github.com/aif-go/ag-core/internal/bootstrap"
	slogmulti "github.com/samber/slog-multi"
	"go.uber.org/fx"
)

type bootstrapBinderAdapter struct {
	inner ag_conf.IBinder
}

func (b *bootstrapBinderAdapter) Bind(i any, name ...string) error {
	return b.inner.Bind(i, name...)
}

type readOnlyEnvironment struct {
	env *ag_conf.StandardEnvironment
}

func (r *readOnlyEnvironment) ContainsProperty(key string) bool { return r.env.ContainsProperty(key) }
func (r *readOnlyEnvironment) GetProperty(key string) string    { return r.env.GetProperty(key) }
func (r *readOnlyEnvironment) GetPropertyDefault(key, def string) string {
	return r.env.GetPropertyDefault(key, def)
}
func (r *readOnlyEnvironment) GetRequiredProperty(key string) (string, error) {
	return r.env.GetRequiredProperty(key)
}
func (r *readOnlyEnvironment) ResolvePlaceholders(text string) string {
	return r.env.ResolvePlaceholders(text)
}
func (r *readOnlyEnvironment) ResolveRequiredPlaceholders(text string) (string, error) {
	return r.env.ResolveRequiredPlaceholders(text)
}
func (r *readOnlyEnvironment) Explain(key string) ag_conf.PropertyTrace {
	return r.env.Explain(key)
}

type cryptoConfig struct {
	Strict bool `value:"${strict:false}"`
}

type providerEntry struct {
	provider ag_conf.ConfigSourceProvider
	refs     []ag_conf.SourceRef
}

// BootstrapArtifacts 保存 bootstrap 容器向主容器交接的值级产物。
type BootstrapArtifacts struct {
	ReadOnlyEnv   IReadOnlyEnvironment
	Logger        *slog.Logger
	LogBuilder    *agslog.Builder
	Registry      *ag_crypto.EncryptorRegistry
	RingBuffer    *ag_log.RingBufferHandler
	StrictCrypto  bool
	rawEnv        *ag_conf.StandardEnvironment
	providerRefs  []providerEntry
	bootApp       *fx.App
	prevDefLogger *slog.Logger
}

// Stop 在主容器完全停止后关闭 bootstrap 容器，并恢复先前的默认日志器。
func (ba *BootstrapArtifacts) Stop(ctx context.Context) error {
	if ba == nil {
		return nil
	}
	var err error
	if ba.bootApp != nil {
		err = ba.bootApp.Stop(ctx)
	}
	if ba.prevDefLogger != nil {
		slog.SetDefault(ba.prevDefLogger)
	}
	return err
}

// RunWithContext 启动双容器应用并阻塞至信号或 ctx 取消，按 Main.Stop -> Boot.Stop 顺序优雅停机。
// 会自动合并通过 RegisterModule 登记的模块与本次显式传入的 modules。
func RunWithContext(ctx context.Context, modules ...any) error {
	allModules := append(getRegisteredModules(), modules...)
	bootOpts, mainOpts, condOpts, err := splitModules(allModules...)
	if err != nil {
		return err
	}

	artifacts, err := StartBootstrap(ctx, bootOpts...)
	if err != nil {
		return err
	}

	mainApp, err := BuildMainApp(artifacts, mainOpts, condOpts)
	if err != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = artifacts.Stop(stopCtx)
		cancel()
		return err
	}

	if err := mainApp.Start(ctx); err != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = artifacts.Stop(stopCtx)
		cancel()
		return fmt.Errorf("main container start failed: %w", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-sigCh:
		artifacts.Logger.Info("received termination signal")
	case <-ctx.Done():
		artifacts.Logger.Info("context canceled")
	}
	signal.Stop(sigCh)

	stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	mainErr := mainApp.Stop(stopCtx)
	bootErr := artifacts.Stop(stopCtx)
	return errors.Join(mainErr, bootErr)
}

func splitModules(modules ...any) (bootOpts []fx.Option, mainOpts []fx.Option, condOpts []ConditionalOpt, err error) {
	// 对具有非空 Name 的 StagedModule，后传入的同名模块（例如 ag.Run 显式传入）覆盖先注册的（例如 init 自动注册）
	stagedLastIdx := make(map[string]int)
	for i, m := range modules {
		switch v := m.(type) {
		case StagedModule:
			if v.Name != "" {
				stagedLastIdx[v.Name] = i
			}
		case *StagedModule:
			if v != nil && v.Name != "" {
				stagedLastIdx[v.Name] = i
			}
		}
	}

	var rawCondOpts []ConditionalOpt
	for i, m := range modules {
		switch v := m.(type) {
		case nil:
			continue
		case StagedModule:
			if v.Name != "" && stagedLastIdx[v.Name] != i {
				continue
			}
			bootOpts = append(bootOpts, v.Bootstrap...)
			mainOpts = append(mainOpts, v.Main...)
			rawCondOpts = append(rawCondOpts, v.MainConditional...)
		case *StagedModule:
			if v != nil {
				if v.Name != "" && stagedLastIdx[v.Name] != i {
					continue
				}
				bootOpts = append(bootOpts, v.Bootstrap...)
				mainOpts = append(mainOpts, v.Main...)
				rawCondOpts = append(rawCondOpts, v.MainConditional...)
			}
		case fx.Option:
			mainOpts = append(mainOpts, v)
		case ConditionalOpt:
			rawCondOpts = append(rawCondOpts, v)
		default:
			return nil, nil, nil, fmt.Errorf("ag.Run: unsupported module type %T", m)
		}
	}

	condLastIdx := make(map[string]int)
	for i, co := range rawCondOpts {
		if co.Name != "" {
			condLastIdx[co.Name] = i
		}
	}
	for i, co := range rawCondOpts {
		if co.Name != "" && condLastIdx[co.Name] != i {
			continue
		}
		condOpts = append(condOpts, co)
	}
	return bootOpts, mainOpts, condOpts, nil
}

type bootInProviders struct {
	fx.In
	Providers []ag_conf.ConfigSourceProvider `group:"ag_conf.providers"`
}

type bootInCrypto struct {
	fx.In
	Factories []ag_crypto.EncryptorFactory      `group:"agcrypto.factories"`
	Items     []ag_crypto.EncryptorRegistration `group:"agcrypto.encryptors"`
}

// StartBootstrap 执行七阶段引导容器初始化并返回交接产物。
func StartBootstrap(ctx context.Context, extraBootOpts ...fx.Option) (*BootstrapArtifacts, error) {
	// Stage 0: 日志环形缓冲接管 slog.SetDefault
	prevLogger := slog.Default()
	ring := ag_log.NewRingBufferHandler(2048, slog.LevelDebug)
	slog.SetDefault(slog.New(ring))
	slog.Info("bootstrap stage [RingBuffer] ready")

	var artifacts *BootstrapArtifacts

	baseBootOpts := []fx.Option{
		fx.NopLogger,
		fx.Supply(ring),
		ag_log.FxAgLogBuilderProvide,
		fx.Provide(
			// Stage 1: EnvReady + BootstrapBinder
			func() (*ag_conf.StandardEnvironment, ag_conf.IConfigurableEnvironment, BootstrapBinder, bootstrap.EnvReady, error) {
				env, err := ag_conf.NewStandardEnvironment()
				if err != nil {
					return nil, nil, nil, bootstrap.EnvReady{}, fmt.Errorf("bootstrap stage [EnvReady] failed: %w", err)
				}
				binder := &bootstrapBinderAdapter{
					inner: ag_conf.NewConfigurationPropertiesBinderWithWatcher(env, nil),
				}
				slog.Info("bootstrap stage [EnvReady] completed")
				return env, env, binder, bootstrap.EnvReady{}, nil
			},

			// Stage 2: LocalConfLoaded
			func(_ bootstrap.EnvReady, env *ag_conf.StandardEnvironment) (bootstrap.LocalConfLoaded, error) {
				if err := ag_conf.LoadLocalConfigFilesOnly(env); err != nil {
					return bootstrap.LocalConfLoaded{}, fmt.Errorf("bootstrap stage [LocalConfLoaded] failed: %w", err)
				}
				slog.Info("bootstrap stage [LocalConfLoaded] completed")
				return bootstrap.LocalConfLoaded{}, nil
			},

			// Stage 3: EncryptorsReady (只允许读取本地/环境变量/-D)
			func(_ bootstrap.LocalConfLoaded, binder BootstrapBinder, in bootInCrypto) (*ag_crypto.EncryptorRegistry, *cryptoConfig, bootstrap.EncryptorsReady, error) {
				reg := ag_crypto.NewEncryptorRegistry()
				if err := reg.Register("base64", "", ag_crypto.Base64Encryptor); err != nil {
					return nil, nil, bootstrap.EncryptorsReady{}, fmt.Errorf("bootstrap stage [EncryptorsReady] failed: %w", err)
				}
				if err := reg.SetDefault(ag_crypto.Base64Encryptor); err != nil {
					return nil, nil, bootstrap.EncryptorsReady{}, fmt.Errorf("bootstrap stage [EncryptorsReady] failed: %w", err)
				}
				for _, fac := range in.Factories {
					if fac == nil {
						continue
					}
					regs, err := fac(binder)
					if err != nil {
						return nil, nil, bootstrap.EncryptorsReady{}, fmt.Errorf("bootstrap stage [EncryptorsReady] failed: %w", err)
					}
					for _, item := range regs {
						if err := reg.Register(item.Name, item.KeyID, item.Enc); err != nil {
							return nil, nil, bootstrap.EncryptorsReady{}, fmt.Errorf("bootstrap stage [EncryptorsReady] failed: %w", err)
						}
					}
				}
				for _, item := range in.Items {
					if err := reg.Register(item.Name, item.KeyID, item.Enc); err != nil {
						return nil, nil, bootstrap.EncryptorsReady{}, fmt.Errorf("bootstrap stage [EncryptorsReady] failed: %w", err)
					}
				}
				cc := &cryptoConfig{}
				if err := binder.Bind(cc, "ag.crypto"); err != nil {
					return nil, nil, bootstrap.EncryptorsReady{}, fmt.Errorf("bootstrap stage [EncryptorsReady] bind ag.crypto failed: %w", err)
				}
				slog.Info("bootstrap stage [EncryptorsReady] completed", "strict", cc.Strict)
				return reg, cc, bootstrap.EncryptorsReady{}, nil
			},

			// Stage 4: LocalSecretsReady (解密本地与环境变量源，确保配置中心连线密码可用)
			func(_ bootstrap.EncryptorsReady, env *ag_conf.StandardEnvironment, reg *ag_crypto.EncryptorRegistry, cc *cryptoConfig) (bootstrap.LocalSecretsReady, error) {
				audit, err := ag_conf.DecryptPropertySources(env, ag_conf.DecryptOptions{
					Registry:           reg,
					Strict:             cc.Strict,
					SourcePrefixFilter: []string{ag_conf.SourceKeySysPrefix, ag_conf.SourceKeyLocalPrefix},
				})
				if err != nil {
					return bootstrap.LocalSecretsReady{}, fmt.Errorf("bootstrap stage [LocalSecretsReady] failed: %w", err)
				}
				if audit != nil && len(audit.LegacyKeys) > 0 {
					slog.Warn("local unnamed cipher keys decrypted with default base64 encryptor", "keys", audit.LegacyKeys)
				}
				slog.Info("bootstrap stage [LocalSecretsReady] completed")
				return bootstrap.LocalSecretsReady{}, nil
			},

			// Stage 5: RemoteConfLoaded -> SecretsReady
			func(_ bootstrap.LocalSecretsReady, env *ag_conf.StandardEnvironment, binder BootstrapBinder, reg *ag_crypto.EncryptorRegistry, cc *cryptoConfig, in bootInProviders) ([]providerEntry, bootstrap.RemoteConfLoaded, bootstrap.SecretsReady, error) {
				var entries []providerEntry
				type loadedRef struct {
					ref ag_conf.SourceRef
					ps  ag_conf.IPropertySource
				}
				var allLoaded []loadedRef

				for _, p := range in.Providers {
					if p == nil {
						continue
					}
					refs, err := p.DiscoverRefs(binder)
					if err != nil {
						return nil, bootstrap.RemoteConfLoaded{}, bootstrap.SecretsReady{}, fmt.Errorf("bootstrap stage [RemoteConfLoaded] discover %s failed: %w", p.Name(), err)
					}
					if len(refs) == 0 {
						continue
					}
					entries = append(entries, providerEntry{provider: p, refs: refs})
					for _, ref := range refs {
						raws, err := p.Load(ctx, ref)
						if err != nil {
							if ref.Optional {
								slog.Warn("optional remote config skipped", "provider", p.Name(), "businessID", ref.BusinessID, "err", err)
								continue
							}
							return nil, bootstrap.RemoteConfLoaded{}, bootstrap.SecretsReady{}, fmt.Errorf("bootstrap stage [RemoteConfLoaded] load %s/%s failed: %w", p.Name(), ref.BusinessID, err)
						}
						for _, raw := range raws {
							ps, err := raw.ToPropertySource()
							if err != nil {
								return nil, bootstrap.RemoteConfLoaded{}, bootstrap.SecretsReady{}, fmt.Errorf("bootstrap stage [RemoteConfLoaded] parse %s failed: %w", raw.Name, err)
							}
							allLoaded = append(allLoaded, loadedRef{ref: ref, ps: ps})
						}
					}
				}

				sort.SliceStable(allLoaded, func(i, j int) bool {
					return allLoaded[i].ref.Order < allLoaded[j].ref.Order
				})

				pss := env.GetPropertySources()
				for i := len(allLoaded) - 1; i >= 0; i-- {
					item := allLoaded[i]
					anchor := item.ref.Anchor
					if anchor == "" {
						anchor = ag_conf.SourceKeySystemEnvironment
					}
					after := item.ref.Position == ag_conf.AnchorAfter
					if err := pss.InsertSourcePairAt(anchor, after, item.ps, nil); err != nil {
						pss.AddLast(item.ps)
					}
				}
				slog.Info("bootstrap stage [RemoteConfLoaded] completed", "sources", len(allLoaded))

				audit, err := ag_conf.DecryptPropertySources(env, ag_conf.DecryptOptions{
					Registry: reg,
					Strict:   cc.Strict,
				})
				if err != nil {
					return nil, bootstrap.RemoteConfLoaded{}, bootstrap.SecretsReady{}, fmt.Errorf("bootstrap stage [SecretsReady] failed: %w", err)
				}
				if audit != nil && len(audit.LegacyKeys) > 0 {
					slog.Warn("unnamed cipher keys decrypted with default base64 encryptor; consider migrating or enabling ag.crypto.strict", "keys", audit.LegacyKeys)
				}
				slog.Info("bootstrap stage [SecretsReady] completed")
				return entries, bootstrap.RemoteConfLoaded{}, bootstrap.SecretsReady{}, nil
			},

			// 受 SecretsReady 门控的只读 IBinder：仅供阶段 6 ag_log 及其子模块绑定已解密配置（Stage 1~5 不可见）
			func(_ bootstrap.SecretsReady, env *ag_conf.StandardEnvironment) ag_conf.IBinder {
				return ag_conf.NewConfigurationPropertiesBinderWithWatcher(env, nil)
			},

			// Stage 6: LoggerReady（优先使用 ag_bootstrap_logger；否则使用 ag_log Builder 按已解密配置构造真实日志器）
			func(_ bootstrap.SecretsReady, ring *ag_log.RingBufferHandler, builder *agslog.Builder, in struct {
				fx.In
				CustomLogger *slog.Logger `name:"ag_bootstrap_logger" optional:"true"`
			}) (*slog.Logger, bootstrap.LoggerReady, error) {
				var logger *slog.Logger
				if in.CustomLogger != nil {
					logger = in.CustomLogger
				} else {
					// 防止未配置 aglog.topHandler 时 Builder 回退到 slog.Default() 而误包 RingBufferHandler 形成递归
					fallbackHandler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
					slog.SetDefault(slog.New(fallbackHandler))

					built, err := builder.Rebuild()
					if err != nil {
						return nil, bootstrap.LoggerReady{}, fmt.Errorf("bootstrap stage [LoggerReady] build ag_log failed: %w", err)
					}
					logger = built
				}
				agslog.SetDefaultTop(logger)
				if _, err := ring.FlushTo(ctx, logger.Handler()); err != nil {
					return nil, bootstrap.LoggerReady{}, fmt.Errorf("bootstrap stage [LoggerReady] flush failed: %w", err)
				}
				logger.Info("bootstrap stage [LoggerReady] completed")
				return logger, bootstrap.LoggerReady{}, nil
			},

			// Stage 7: 打包交接产物
			func(
				_ bootstrap.LoggerReady,
				env *ag_conf.StandardEnvironment,
				logger *slog.Logger,
				builder *agslog.Builder,
				reg *ag_crypto.EncryptorRegistry,
				cc *cryptoConfig,
				ring *ag_log.RingBufferHandler,
				entries []providerEntry,
			) *BootstrapArtifacts {
				return &BootstrapArtifacts{
					ReadOnlyEnv:  &readOnlyEnvironment{env: env},
					Logger:       logger,
					LogBuilder:   builder,
					Registry:     reg,
					RingBuffer:   ring,
					StrictCrypto: cc.Strict,
					rawEnv:       env,
					providerRefs: entries,
				}
			},
		),
		fx.Populate(&artifacts),
	}

	allBootOpts := append(baseBootOpts, extraBootOpts...)
	bootApp := fx.New(allBootOpts...)
	if err := bootApp.Err(); err != nil {
		slog.SetDefault(prevLogger)
		return nil, err
	}
	if err := bootApp.Start(ctx); err != nil {
		slog.SetDefault(prevLogger)
		return nil, err
	}
	artifacts.bootApp = bootApp
	artifacts.prevDefLogger = prevLogger
	return artifacts, nil
}

// BuildMainApp 消费 bootstrap 产物，计算条件装配并构造主容器 fx.App。
// 注意：主容器仅提供 IReadOnlyEnvironment 与业务 IBinder，严禁提供 IConfigurableEnvironment 与 BootstrapBinder。
func BuildMainApp(artifacts *BootstrapArtifacts, mainOpts []fx.Option, condOpts []ConditionalOpt) (*fx.App, error) {
	if artifacts == nil {
		return nil, fmt.Errorf("bootstrap artifacts is nil")
	}

	var enabledNames []string
	var skipped []string
	var enabledCondOpts []fx.Option
	for _, co := range condOpts {
		if co.Predicate == nil || co.Predicate(artifacts.ReadOnlyEnv) {
			if co.Option != nil {
				enabledCondOpts = append(enabledCondOpts, co.Option)
			}
			if co.Name != "" {
				enabledNames = append(enabledNames, co.Name)
			}
		} else {
			if co.Name != "" {
				skipped = append(skipped, co.Name)
			}
		}
	}
	if artifacts.Logger != nil && (len(enabledNames) > 0 || len(skipped) > 0) {
		artifacts.Logger.Info("conditional auto-configuration evaluated",
			slog.Any("enabled", enabledNames),
			slog.Any("skipped", skipped),
		)
	}

	wm := ag_conf.NewWatcherManagerInstance(artifacts.rawEnv)
	wm.SetDecryptOptions(ag_conf.DecryptOptions{
		Registry: artifacts.Registry,
		Strict:   artifacts.StrictCrypto,
	})
	binder := ag_conf.NewConfigurationPropertiesBinderWithWatcher(artifacts.rawEnv, wm)

	// 过渡兼容：为仍直接读取包级全局 ag_conf.Binder / ag_conf.WatcherM 的存量插件（如 agslog_logserver@v0.0.2）赋值
	ag_conf.WatcherM = wm
	ag_conf.Binder = binder

	coreMainOpts := []fx.Option{
		ag_service.FxAgServiceMode,
		fx.Supply(
			fx.Annotate(artifacts.ReadOnlyEnv, fx.As(new(IReadOnlyEnvironment))),
			fx.Annotate(artifacts.ReadOnlyEnv, fx.As(new(ag_conf.IPropertyResolver))),
			artifacts.Logger,
			artifacts.Registry,
			artifacts.RingBuffer,
			wm,
			fx.Annotate(binder, fx.As(new(ag_conf.IBinder))),
		),
		fx.Provide(
			fx.Annotate(
				ag_conf.NewWatcherServer,
				fx.As(new(ag_server.Server)),
				fx.ResultTags(`group:"ag_servers"`),
			),
			func(in struct {
				fx.In
				Servers []ag_server.Server `group:"ag_servers"`
			}, lc fx.Lifecycle) *ag_app.App {
				activeServers := make([]ag_server.Server, 0, len(in.Servers))
				for _, srv := range in.Servers {
					if srv != nil {
						activeServers = append(activeServers, srv)
					}
				}
				app := &ag_app.App{
					Servers: activeServers,
					Logger:  artifacts.Logger,
				}
				lc.Append(fx.Hook{
					OnStart: func(ctx context.Context) error { return app.Start(ctx) },
					OnStop:  func(ctx context.Context) error { return app.Stop(ctx) },
				})
				return app
			},
		),
		fx.Invoke(func(lc fx.Lifecycle, _ *ag_app.App, extraLog struct {
			fx.In
			Handlers    []slog.Handler            `group:"agslog.handler"`
			Handlerss   [][]slog.Handler          `group:"agslog.handlers"`
			Factorys    []*agslog.HandlerFactory  `group:"agslog.factory"`
			Factoryss   [][]*agslog.HandlerFactory `group:"agslog.factorys"`
			Middlewares []slogmulti.Middleware    `group:"agslog.middleware"`
			Providers   []agslog.LogHandlerProvider `group:"agslog.providers"`
		}) error {
			var providerHandlers []slog.Handler
			for _, p := range extraLog.Providers {
				if p == nil {
					continue
				}
				hs, err := p.BuildHandlers(binder)
				if err != nil {
					return fmt.Errorf("main agslog provider %q build handlers: %w", p.Name(), err)
				}
				providerHandlers = append(providerHandlers, hs...)
			}
			if artifacts.LogBuilder != nil && (len(extraLog.Handlers) > 0 || len(extraLog.Handlerss) > 0 || len(extraLog.Factorys) > 0 || len(extraLog.Factoryss) > 0 || len(extraLog.Middlewares) > 0 || len(providerHandlers) > 0) {
				artifacts.LogBuilder.
					AddHandlers(extraLog.Handlers).
					AddHandlerss(extraLog.Handlerss).
					AddHandlers(providerHandlers).
					AddHandlerFactorys(extraLog.Factorys).
					AddHandlerFactoryss(extraLog.Factoryss).
					AddMiddlewares(extraLog.Middlewares...)
				rebuilt, err := artifacts.LogBuilder.Rebuild()
				if err != nil {
					return fmt.Errorf("rebuild main ag_log with extra handlers: %w", err)
				}
				agslog.SetDefaultTop(rebuilt)
			}

			for _, entry := range artifacts.providerRefs {
				e := entry
				lc.Append(fx.Hook{
					OnStart: func(ctx context.Context) error {
						err := e.provider.Watch(ctx, e.refs, wm.NotifyChange)
						if err != nil && !errors.Is(err, ag_conf.ErrWatchNotSupported) {
							return fmt.Errorf("start watch for provider %s: %w", e.provider.Name(), err)
						}
						return nil
					},
				})
			}
			return nil
		}),
	}

	allOpts := make([]fx.Option, 0, len(coreMainOpts)+len(mainOpts)+len(enabledCondOpts))
	allOpts = append(allOpts, coreMainOpts...)
	allOpts = append(allOpts, mainOpts...)
	allOpts = append(allOpts, enabledCondOpts...)

	app := fx.New(allOpts...)
	if err := app.Err(); err != nil {
		if len(skipped) > 0 && strings.Contains(err.Error(), "missing type") {
			return nil, fmt.Errorf("main container assembly failed (skipped conditional modules: %v): %w", skipped, err)
		}
		return nil, fmt.Errorf("main container assembly failed: %w", err)
	}
	return app, nil
}

type callbackWatcher struct {
	pss []ag_conf.IPropertySource
}

func (c *callbackWatcher) Start(_ context.Context, doChange ag_conf.ChangePropertySources) {
	if len(c.pss) > 0 {
		doChange(c.pss)
	}
}

func (c *callbackWatcher) Stop() {}

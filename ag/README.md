# ag：双容器七阶段 Bootstrap 装配指南

`ag` 包提供了 `ag-core` 的统一应用启动门面（[`ag.Run`](file:///home/antigravity/aif-go/ag-core/ag/ag.go) / [`ag.RunWithContext`](file:///home/antigravity/aif-go/ag-core/ag/bootstrap_runner.go)），通过**两个 `fx.App` 容器 + 七个类型约束阶段**解决日志延迟、加密器注册晚于解密、远程配置拉取晚于业务构造函数绑定等启动期耦合问题。

---

## 1. 架构总览

```text
第一层  进程级输入：-D 命令行参数 · OS 环境变量 · 本地 app.yml / app_{profile}.yml
           │
           ▼
第二层  Bootstrap 容器（成员由 StagedModule.Bootstrap 汇聚）
           Stage 0: RingBufferHandler 接管 slog.SetDefault
        → Stage 1: EnvReady（创建唯一 Environment + BootstrapBinder）
        → Stage 2: LocalConfLoaded（加载并扁平化本地配置文件）
        → Stage 3: EncryptorsReady（按本地/环境配置构造加密器实例）
        → Stage 4: LocalSecretsReady（解密本地/环境源，确保配置中心建连密码可用）
        → Stage 5: RemoteConfLoaded → SecretsReady（SPI 拉取远程配置 + 全量幂等解密）
        → Stage 6: LoggerReady（构造真实日志器 + 接管 slog.SetDefault + Flush 缓冲）
        → Stage 7: 打包交接产物 BootstrapArtifacts
           │
           ▼  ←── 计算 ConditionalModule 条件装配
第三/四层 主容器（成员由 StagedModule.Main + 普通 fx.Option + 命中条件的模块汇聚）
           只暴露 IReadOnlyEnvironment、业务 IBinder（带 WatcherManager）与服务实例
           停机顺序：Main.Stop → Boot.Stop（最后刷盘关闭异步日志）
```

---

## 2. 快速上手：业务 `main.go`

### 方式一：单行 `ag.Run()`（推荐，类似 `SpringApplication.run`）

在 `internal/init.go`（或各 `init()`）中通过 `ag.RegisterModule(...)` 登记业务模块与扩展模块，`main.go` 只需一行：

```go
package main

import (
	_ "ag-layout-demo/internal" // internal/init.go 内调用 ag.RegisterModule(...)
	"github.com/aif-go/ag-core/ag"
)

func main() {
	ag.Run()
}
```

### 方式二：在 `main.go` 显式传入模块

也可以直接将 [`StagedModule`](file:///home/antigravity/aif-go/ag-core/ag/ag.go)、普通 `fx.Option` 和 [`ConditionalModule`](file:///home/antigravity/aif-go/ag-core/ag/ag.go) 传入 `ag.Run(...)`：

```go
func main() {
	ag.Run(
		agnacos.FxNacosConfigStagedModule(), // 自动分流：Bootstrap 拉配置 + Main 启监听/服务发现
		fxs.FxAppMode,
		hserver.FxAgHertzServerModule,
		kserver.FxKitexServerBaseModule,
		internal.FxInternalModule,
	)
}
```

> 若需要自行处理启动 `error`（而非自动 `log.Fatal`），可调用 `ag.RunWithContext(ctx, modules...) error`。
> 使用 `ag.Run` 时，不再需要手动引入 `fxs.FxAgConfModule` 或 `agnacos.FxEnableNacosRemoteConfigMode`。

---

## 3. 核心能力与使用方式

### 3.1 业务组件读取配置与来源排查

- **结构体绑定（支持热更新）**：在构造函数中注入 `ag_conf.IBinder`，框架保证此时所有本地与远程配置已就绪并完成解密。
  ```go
  func NewDbProperties(binder ag_conf.IBinder) (*DbProperties, error) {
  	p := &DbProperties{}
  	return p, binder.Bind(p, "data.db.user")
  }
  ```
- **只读查询与来源追溯**：注入 `ag.IReadOnlyEnvironment`，调用 `Explain(key)` 获取键的最终生效来源与被覆盖候选源列表（严格不包含明文或密文值）。
  ```go
  trace := env.Explain("data.db.user.dsn")
  ```
- **类型隔离保护**：主容器中不提供 `ag_conf.IConfigurableEnvironment` 与 `ag.BootstrapBinder`；若业务组件误注入这两者，将在启动构造期直接报 `missing type` 失败。

### 3.2 条件装配：`ag.ConditionalModule` 与 `@Conditional` 谓词

在 Bootstrap 完成（本地 + 远程配置加载并解密完毕）、主容器构建之前计算条件谓词。`ag` 包提供了内置声明式谓词组合子（并支持在 `StagedModule.MainConditional` 中挂载）：

```go
ag.Run(
	ag.ConditionalModule(
		"kafka_consumer",
		ag.AllConditions(
			ag.OnPropertyEnabled("feature.mq.enable", false),
			ag.OnPropertyNotEmpty("agsarama.brokers"),
		),
		kafkaConsumerModule,
	),
)
```

内置 `contribute/*` 模块（通过 `aggo plugins` 预扫描全量依赖生成 `ag_plugins_gen.go`，并支持 `aggo plugins add <plugin>` / `aggo plugins remove <plugin>` 持久化增删插件）均遵循 `@Conditional` 按需激活规则，业务无需手写 `With*` 或内部 `FxModule`：
- `agnacos/auto`：Bootstrap 按需拉取配置；主容器分别按 `nacos.config.enable` + `nacos.config.serveraddr` 激活 `IConfigClient`（不要求 `dataids` 非空），按 `nacos.naming.enable` + `nacos.naming.serveraddr` 激活 `INamingClient`。
- `aghertz/auto`：Client 按需惰性实例化；Server 仅在 `hertz.server.enable != false` 且存在注册路由（或显式设置 `hertz.server.enable: true` / `pprof: true`）时创建并监听端口。
- `agkitex/auto`：同时覆盖 Server 与 Client；Client（`*KitexClientSuite`）惰性实例化，Server 仅在 `kitex.server.enable != false` 且存在注册的 Kitex 服务时启动。
- `agdb/auto`：统一聚合 `FxAgDbModule` + `gormdb.FxAicGromdbModule`，仅在 `data.db.enable != false` 且 `data.db.user.dsn` 非空时激活。
- `agredis/auto`、`agsarama/auto`：受 `*.enable` 控制且纯惰性实例化（业务未注入对应 Client 时不建连、不触发必填项报错）。

> **约束**：可被条件排除的模块应为叶子模块；若其他必选模块硬依赖了被跳过的模块，框架会在 `missing type` 错误中自动附带被跳过的模块清单（`skipped conditional modules: [...]`）。

### 3.3 自定义加密器工厂与密钥引用

加密器自身参数（算法、密钥位置、密钥版本）**只能配置在本地配置文件、环境变量或 `-D` 参数中**，禁止放在远程配置中心。

```go
var CryptoStagedModule = ag.StagedModule{
	Name: "custom_sm4",
	Bootstrap: []fx.Option{
		fx.Provide(ag.AsEncryptorFactory(func() ag_crypto.EncryptorFactory {
			return func(r ag_crypto.ConfigReader) ([]ag_crypto.EncryptorRegistration, error) {
				type cfg struct {
					KeyRef string `value:"${keyref:}"`
				}
				c := &cfg{}
				if err := r.Bind(c, "ag.crypto.sm4"); err != nil {
					return nil, err
				}
				key, err := ag_crypto.ResolveKeyRef(c.KeyRef)
				if err != nil {
					return nil, err
				}
				return []ag_crypto.EncryptorRegistration{
					{Name: "sm4", KeyID: "v1", Enc: newSM4Encryptor(key)},
				}, nil
			}
		})),
	},
}
```

`ag_crypto.ResolveKeyRef` 支持的密钥引用前缀：
- `env:VAR_NAME`：读取环境变量（不存在或为空时 Fail-Fast 报错，错误包含 `EncryptorsReady` 阶段名）。
- `file:/path/to/key`：读取本地密钥文件并自动 `TrimSpace` 去除末尾换行符。
- `kms://...`：预留扩展位，当前返回明确未装载提示。

### 3.4 日志系统与外部日志插件 SPI

Bootstrap 阶段 6 已内置挂载 `ag_log`（`agslog` / `slogzap` / `async` / `failover` / `fanout`），在解密配置完成后自动按 `app.yml` 中的 `aglog` 配置构造真实日志器，并将阶段 0～5 缓冲日志全部刷入。

外部日志插件推荐使用显式 SPI [`agslog.LogHandlerProvider`](file:///home/antigravity/aif-go/ag-core/ag/ag_log/agslog/spi.go)（显式接收 `agslog.ConfigReader`，无需依赖包级全局 `ag_conf.Binder`）：

```go
var MyLogPlugin = ag.StagedModule{
	Name: "my_log_plugin",
	Bootstrap: []fx.Option{
		// 放在 Bootstrap 可在 Stage 6 直接参与建构并接收 Stage 0~5 缓冲日志；
		// 放在 Main 也会由主容器自动追加热切换至 agslog_top。
		fx.Provide(ag.AsLogHandlerProvider(NewMyLogHandlerProvider)),
	},
}
```

若需完全替换阶段 6 日志器，仍可通过 `ag.AsBootstrapLogger` 提供自定义 `*slog.Logger`。

### 3.5 严格解密模式（`ag.crypto.strict`）

```yaml
ag:
  crypto:
    strict: true # 默认 false（兼容存量无算法名 {cipher}... 密文并打汇总 WARN）；新项目建议设为 true
```

---

## 4. 旧入口兼容与迁移

- 原有 `fx.New(fxs.FxAgConfModule, ...)` 入口仍完整保留，存量应用无需立即改动即可继续编译运行。
- 新项目或需要接入“远程配置早于构造函数绑定 / 自定义加密器 / 条件装配”的项目，推荐迁移至 `ag.Run(...)`。

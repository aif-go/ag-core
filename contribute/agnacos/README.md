# agnacos：Nacos 配置中心 SPI 与服务发现接入

`contribute/agnacos` 提供了基于 `ag_conf.ConfigSourceProvider` SPI 的 Nacos 配置中心接入实现（[`NacosSourceProvider`](file:///home/antigravity/aif-go/ag-core/contribute/agnacos/config/provider.go)）以及服务发现模块。

---

## 1. 推荐接入方式（Bootstrap 双容器模式）

### 方式一：空导入自动装配（推荐，配合单行 `ag.Run()` + `aggo plugins`）

模块根目录已内置 [ag.plugins](file:///home/antigravity/aif-go/ag-core/contribute/agnacos/ag.plugins) 声明文件（类比 `spring.factories`）。在业务项目中只需执行一次 `aggo plugins`（或配置 `//go:generate aggo plugins`），即可自动扫描依赖并生成 `ag_plugins_gen.go`（可通过 `aggo plugins add/remove` 增删插件）；`main.go` 与业务代码全程零手写导入：

```go
// main.go
//go:generate aggo plugins
package main

import "github.com/aif-go/ag-core/ag"

func main() {
	ag.Run()
}
```

手动引入空导入写法：
```go
import (
	"github.com/aif-go/ag-core/ag"
	_ "github.com/aif-go/ag-core/contribute/agnacos/auto" // 自动注册 FxNacosConfigStagedModule
)
```

### 方式二：显式传入 `StagedModule`

在 `ag.Run(...)` 或 `ag.RegisterModule(...)` 中传入 [`agnacos.FxNacosConfigStagedModule()`](file:///home/antigravity/aif-go/ag-core/contribute/agnacos/staged_module.go)：

```go
ag.Run(
	agnacos.FxNacosConfigStagedModule(),
	// 其他业务模块...
)
```

该模块会自动完成以下两阶段分流：
- **Bootstrap 阶段**：注册 `NacosSourceProvider`，在本地配置（含 `nacos.config.password`）完成本地解密后拉取远程 `dataids`，并完成远程配置解密后再进入业务容器。
- **Main 阶段**：接入服务发现 `FxNacosNamingMode`，并复用同一 Nacos `IConfigClient` 启动 `AutoRefresh` 监听（不会重复建连）。

---

## 2. 配置示例（运维写法零变更）

```yaml
nacos:
  config:
    enable: true
    serveraddr: 127.0.0.1:8848
    namespace: test
    username: nacos
    password: '{cipher}bmFjb3M2' # 本地密文会在连 Nacos 前先由阶段 4 完成解密
    dataids:
      - dataid: app.yaml
        group: DEFAULT_GROUP
        type: yaml
        autorefresh: true
  naming:
    enable: true
    serveraddr: ${nacos.config.serveraddr}
    namespace: ${nacos.config.namespace}
    username: ${nacos.config.username}
    password: ${nacos.config.password}
```

---

## 3. 旧版 Fx 入口兼容

原有的 `agnacos.FxNacosConfigMode`、`agnacos.FxEnableNacosRemoteConfigMode` 与 `agnacos.FxNacosNamingMode` 均保留兼容，存量使用 `fx.New(...)` 的项目可继续正常工作。

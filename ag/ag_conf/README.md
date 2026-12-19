# ag_conf：配置环境、原子刷新与配置中心 SPI

`ag_conf` 提供进程级配置环境、结构体属性绑定、幂等解密钩子、配置来源追溯以及配置中心 SPI。

---

## 1. 属性源优先级全序

从高到低依次为：

1. `-D` 命令行参数（`[SYS]-Properties`）
2. OS 环境变量（`[SYS]-Environment`）
3. 远程配置中心源（按 `SourceRef.Order` 从小到大排序，默认锚定在 `[SYS]-Environment` 之后）
4. 本地 Profile 配置文件（`app_{profile}.yml`）
5. 本地基础配置文件（`app.yml`）

> 每个包含密文的原始属性源紧邻其前都会生成一个配对的 `[DECRYPT]_<SourceName>` 解密副本源，因此解密后的明文在解析时优先级高于对应原源中的密文。

---

## 2. 配置中心 SPI（`ConfigSourceProvider`）

框架已将远程配置中心抽象为极薄的 SPI（[spi.go](file:///home/antigravity/aif-go/ag-core/ag/ag_conf/spi.go)）：

| 职责 | 归属 |
|---|---|
| 格式解析（yaml / properties / json / toml） | `ag_conf` 框架（`RawConfigSource.ToPropertySource`） |
| 幂等解密、按 `Anchor + Order` 插入、必选/可选语义 | `ag_conf` 框架 |
| 连接配置中心、重试/熔断/降级、返回裸数据与监听变更 | `ConfigSourceProvider` 实现 |

```go
type ConfigSourceProvider interface {
	Name() string
	DiscoverRefs(binder ConfigBinder) ([]SourceRef, error)
	Load(ctx context.Context, ref SourceRef) ([]RawConfigSource, error)
	Watch(ctx context.Context, refs []SourceRef, onChange ChangePropertySources) error
}
```

不支持监听的实现可在 `Watch` 中返回 `ag_conf.ErrWatchNotSupported`。

---

## 3. 原子热刷新与来源追溯

- **原子成对替换**：`MutablePropertySources.UpsertSourcePair` 与 `InsertSourcePairAt` 在单次写锁内同步更新原属性源与配对解密副本，防止运行期推送新增密文键时并发读穿透读到 `{cipher}...` 原文。
- **解密后变更比对**：`WatcherManager` 在刷新时先对新源执行解密，再基于「原源 + 解密副本合并后的有效键值」比对差异并触发订阅者重绑。
- **来源追溯 `Explain(key)`**：返回 `PropertyTrace{Key, Found, SourceName, IsDecrypted, Candidates}`，严禁携带明文或密文 Value。

---

## 4. 单元测试辅助

业务组件单测无需拉起完整双容器，可直接使用 [`NewTestBinderFromMap`](file:///home/antigravity/aif-go/ag-core/ag/ag_conf/test_helper.go)：

```go
env, binder, err := ag_conf.NewTestBinderFromMap(map[string]any{
	"db.dsn": "root:pass@tcp(127.0.0.1:3306)/demo",
})
```

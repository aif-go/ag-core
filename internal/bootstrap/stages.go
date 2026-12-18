package bootstrap

// 内部阶段 Phantom Type 链：不对外导出，仅用于在 bootstrap 容器内由类型系统强制保证七个阶段的执行顺序。

// EnvReady 阶段 1 产物：进程级唯一 Environment 已创建，已加载命令行 -D 参数与 OS 环境变量。
type EnvReady struct{}

// LocalConfLoaded 阶段 2 产物：本地配置文件（含 app.profile）已扁平化并加入 Environment。
type LocalConfLoaded struct{}

// EncryptorsReady 阶段 3 产物：加密器工厂已按本地/环境配置完成构造并登记进注册表。
type EncryptorsReady struct{}

// LocalSecretsReady 阶段 4 产物：本地配置、系统属性与环境变量中的密文已完成幂等解密。
type LocalSecretsReady struct{}

// RemoteConfLoaded 阶段 5a 产物：所有 ConfigSourceProvider 的远程配置已拉取并按锚点/顺序插入 Environment。
type RemoteConfLoaded struct{}

// SecretsReady 阶段 5b 产物：全量属性源（含远程配置）已完成终态幂等解密。
type SecretsReady struct{}

// LoggerReady 阶段 6 产物：真实日志器已按解密后配置构造完成，默认 slog 已接管，环形缓冲已刷出。
type LoggerReady struct{}

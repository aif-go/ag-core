package ag_crypto

import "go.uber.org/fx"

// ConfigReader 是传递给加密器工厂的只读配置读取接口（在 bootstrap 阶段由无门槛绑定器实现）。
type ConfigReader interface {
	Bind(target any, prefix ...string) error
}

// EncryptorFactory 是按本地/环境配置延迟构造加密器注册项的工厂函数。
type EncryptorFactory func(reader ConfigReader) ([]EncryptorRegistration, error)

// AsEncryptorFactory 将 EncryptorFactory 包装为 fx group:"agcrypto.factories" 提供者。
func AsEncryptorFactory(factory any) any {
	return fx.Annotate(
		factory,
		fx.ResultTags(`group:"agcrypto.factories"`),
	)
}

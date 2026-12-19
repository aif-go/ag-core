package agredis

import (
	"context"

	"go.uber.org/fx"
)

// FxAgRedisServerMode 是一个 Fx 模块，用于按需（Lazy）初始化 Redis 客户端
var FxAgRedisServerMode = fx.Module("fx_agredis_mode",
	fx.Provide(
		// 初始化配置对象
		NewAgRedisPropertiesByBinder,
		// 注入初始化构建器
		FxNewAgRedisClientBuilder,
		// 通过构建器按需创建AgRedisClient并注册关闭钩子（未注入 AgRedisClient 时不会执行）
		FxCreateClientByBuilder,
	),
)

// FxCreateClientByBuilder 按需创建 AgRedisClient 并挂载生命周期关闭钩子。
func FxCreateClientByBuilder(lc fx.Lifecycle, builder *AgRedisClientBuilder) (AgRedisClient, error) {
	client, err := CreateClientByBuilder(builder)
	if err != nil {
		return nil, err
	}
	registerHooks(lc, client)
	return client, nil
}

// registerHooks 注册生命周期钩子
// TODO 生命周期钩子是否能在框架层面进行支持，因为套件需要能自恢复能力，需要在框架层面进行支持
func registerHooks(lc fx.Lifecycle, client AgRedisClient) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// 启动时健康检查
			// return client.Ping(ctx)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			// 关闭连接
			return client.Close()
		},
	})
}

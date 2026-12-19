// Package auto 通过空导入自动向 ag.Run() 注册按需惰性初始化的 Redis 模块（受 agredis.enable 控制）。
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agredis"
)

// FxAgRedisStagedModule 返回受 agredis.enable 控制且按需惰性实例化的 Redis 自动装配模块。
func FxAgRedisStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "agredis",
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"agredis",
				ag.OnPropertyEnabled("agredis.enable", true),
				agredis.FxAgRedisServerMode,
			),
		},
	}
}

func init() {
	ag.RegisterModule(FxAgRedisStagedModule())
}

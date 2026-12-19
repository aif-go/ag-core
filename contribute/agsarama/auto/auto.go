// Package auto 通过空导入自动向 ag.Run() 注册按需惰性初始化的 Sarama Kafka 模块（受 agsarama.enable 控制）。
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agsarama"
)

// FxAgsaramaStagedModule 返回受 agsarama.enable 控制且按需惰性实例化的 Kafka 自动装配模块。
func FxAgsaramaStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "agsarama",
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"agsarama",
				ag.OnPropertyEnabled("agsarama.enable", true),
				agsarama.FxAgsaramaModule,
			),
		},
	}
}

func init() {
	ag.RegisterModule(FxAgsaramaStagedModule())
}

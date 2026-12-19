// Package auto 通过空导入自动向 ag.Run() 按条件注册 agdb（FxAgDbModule + gormdb.FxAicGromdbModule）。
// 仅当 data.db.enable != false 且配置了 data.db.user.dsn 时激活，无需业务手动引入两个内部模块。
package auto

import (
	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/contribute/agdb"
	"github.com/aif-go/ag-core/contribute/agdb/gormdb"
	"go.uber.org/fx"
)

// FxAgDbStagedModule 返回聚合了事务切面、BaseDao 与 GORM 数据源的条件自动装配模块。
func FxAgDbStagedModule() ag.StagedModule {
	return ag.StagedModule{
		Name: "agdb",
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"agdb_gorm",
				ag.AllConditions(
					ag.OnPropertyEnabled("data.db.enable", true),
					ag.OnPropertyNotEmpty("data.db.user.dsn"),
				),
				fx.Options(
					agdb.FxAgDbModule,
					gormdb.FxAicGromdbModule,
				),
			),
		},
	}
}

func init() {
	ag.RegisterModule(FxAgDbStagedModule())
}

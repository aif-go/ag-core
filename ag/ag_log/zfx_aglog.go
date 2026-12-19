package ag_log

import (
	"github.com/aif-go/ag-core/ag/ag_log/agslog"
	"github.com/aif-go/ag-core/ag/ag_log/async"
	"github.com/aif-go/ag-core/ag/ag_log/failover"
	"github.com/aif-go/ag-core/ag/ag_log/fanout"
	"github.com/aif-go/ag-core/ag/ag_log/slogzap"
	"log/slog"

	"go.uber.org/fx"
)

// FxAgLogBuilderProvide 提供 ag_log 全套日志能力（agslog / fanout / failover / async / slogzap）的 Builder，
// 供 Bootstrap 阶段 6 在解密配置后构造真实日志器。
var FxAgLogBuilderProvide = fx.Options(
	agslog.FxAgSlogBuilderProvide,
	fanout.FxAgSlogFanoutProvide,
	failover.FxAgSlogFailoverProvide,
	async.FxAglogAsyncProvide,
	slogzap.FxAgSlogZapProvide,
)

var FxAglogMode = fx.Module("ag_log",
	FxAgLogBuilderProvide,
	fx.Provide(agslog.FxBuildTopLog),

	fx.Invoke(func(logger *slog.Logger) {
		logger.Info("slog is ready")
	}),
)

package ag_test

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	"github.com/aif-go/ag-core/ag/ag_server"
	"go.uber.org/fx"
)

func TestConditionHelpersAndStagedModuleConditional(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "app.yml")
	yamlContent := `
nacos:
  config:
    serveraddr: 127.0.0.1:8848
  naming:
    enable: true
    serveraddr: ${nacos.config.serveraddr}
data:
  db:
    enable: false
    user:
      dsn: root:pass@tcp(127.0.0.1:3306)/demo
`
	if err := os.WriteFile(conf, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}
	origArgs := os.Args
	os.Args = []string{"testbin", "-Dapp.conf=" + conf}
	t.Cleanup(func() { os.Args = origArgs })

	var namingEnabled atomic.Bool
	var dbEnabled atomic.Bool
	var overridden atomic.Int32

	modV1 := ag.StagedModule{
		Name: "demo_override",
		Main: []fx.Option{
			fx.Invoke(func() { overridden.Add(10) }),
		},
	}
	modV2 := ag.StagedModule{
		Name: "demo_override",
		Main: []fx.Option{
			fx.Invoke(func() { overridden.Add(1) }),
		},
	}

	condMod := ag.StagedModule{
		Name: "demo_cond",
		Main: []fx.Option{
			// 验证返回 nil ag_server.Server 不会触发 panic
			fx.Provide(fx.Annotate(
				func() ag_server.Server { return nil },
				fx.ResultTags(`group:"ag_servers"`),
			)),
		},
		MainConditional: []ag.ConditionalOpt{
			ag.ConditionalModule(
				"test_naming",
				ag.AllConditions(
					ag.OnPropertyEnabled("nacos.naming.enable", true),
					ag.OnPropertyNotEmpty("nacos.naming.serveraddr"),
				),
				fx.Invoke(func() { namingEnabled.Store(true) }),
			),
			ag.ConditionalModule(
				"test_db",
				ag.AllConditions(
					ag.OnPropertyEnabled("data.db.enable", true),
					ag.OnPropertyNotEmpty("data.db.user.dsn"),
				),
				fx.Invoke(func() { dbEnabled.Store(true) }),
			),
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	if err := ag.RunWithContext(ctx, modV1, modV2, condMod); err != nil {
		t.Fatalf("RunWithContext failed: %v", err)
	}

	if !namingEnabled.Load() {
		t.Fatalf("expected test_naming conditional module to be enabled via placeholder serveraddr")
	}
	if dbEnabled.Load() {
		t.Fatalf("expected test_db conditional module to be skipped because data.db.enable=false")
	}
	if overridden.Load() != 1 {
		t.Fatalf("expected later StagedModule with same Name to override earlier one, got %d", overridden.Load())
	}
}

package auto_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	_ "github.com/aif-go/ag-core/contribute/agredis/auto"
)

func TestAgRedisAutoIsLazyWhenUninjected(t *testing.T) {
	// 未配置 agredis.config.addrs（required:"true"），但业务未注入 AgRedisClient，应完全惰性不报错
	conf := filepath.Join(t.TempDir(), "app.yml")
	if err := os.WriteFile(conf, []byte("appName: no-redis-consumer\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origArgs := os.Args
	os.Args = []string{"testbin", "-Dapp.conf=" + conf}
	t.Cleanup(func() { os.Args = origArgs })

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	if err := ag.RunWithContext(ctx); err != nil {
		t.Fatalf("expected agredis/auto to remain lazy when AgRedisClient is not injected, got: %v", err)
	}
}

package auto_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	_ "github.com/aif-go/ag-core/contribute/aghertz/auto"
	hzclient "github.com/cloudwego/hertz/pkg/app/client"
	"go.uber.org/fx"
)

func TestHertzAutoSkipsServerWhenNoRoutesAndProvidesLazyClient(t *testing.T) {
	// 先占用默认 7000 端口，证明 0 路由时 aghertz/auto 不会盲目启动 Hertz Server 导致端口冲突
	ln, err := net.Listen("tcp", "127.0.0.1:7000")
	if err == nil {
		defer ln.Close()
	}

	conf := filepath.Join(t.TempDir(), "app.yml")
	if err := os.WriteFile(conf, []byte("appName: hertz-conditional-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origArgs := os.Args
	os.Args = []string{"testbin", "-Dapp.conf=" + conf}
	t.Cleanup(func() { os.Args = origArgs })

	var gotClient *hzclient.Client
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	err = ag.RunWithContext(ctx, fx.Invoke(func(cli *hzclient.Client) {
		gotClient = cli
	}))
	if err != nil {
		t.Fatalf("ag.RunWithContext with aghertz/auto failed: %v", err)
	}
	if gotClient == nil {
		t.Fatalf("expected Hertz client to be lazily provided by aghertz/auto")
	}
}

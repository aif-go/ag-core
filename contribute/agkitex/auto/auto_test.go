package auto_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	_ "github.com/aif-go/ag-core/contribute/agkitex/auto"
	agkclient "github.com/aif-go/ag-core/contribute/agkitex/client"
	"go.uber.org/fx"
)

func TestKitexAutoSkipsServerWhenNoServicesAndProvidesLazyClientSuite(t *testing.T) {
	// 占用默认 7000 端口，证明 0 服务注册时 agkitex/auto 不会启动空 Kitex Server，且会自动提供 KitexClientSuite
	ln, err := net.Listen("tcp", "127.0.0.1:7000")
	if err == nil {
		defer ln.Close()
	}

	conf := filepath.Join(t.TempDir(), "app.yml")
	if err := os.WriteFile(conf, []byte("kitex:\n  client:\n    resolver:\n      enable: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origArgs := os.Args
	os.Args = []string{"testbin", "-Dapp.conf=" + conf}
	t.Cleanup(func() { os.Args = origArgs })

	var gotSuite *agkclient.KitexClientSuite
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	err = ag.RunWithContext(ctx, fx.Invoke(func(suite *agkclient.KitexClientSuite) {
		gotSuite = suite
	}))
	if err != nil {
		t.Fatalf("ag.RunWithContext with agkitex/auto failed: %v", err)
	}
	if gotSuite == nil {
		t.Fatalf("expected *KitexClientSuite to be automatically provided by agkitex/auto")
	}
}

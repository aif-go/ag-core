package auto_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	_ "github.com/aif-go/ag-core/contribute/agdb/auto"
)

func TestAgDbAutoSkipsWhenDSNMissing(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "app.yml")
	if err := os.WriteFile(conf, []byte("appName: stateless-service\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origArgs := os.Args
	os.Args = []string{"testbin", "-Dapp.conf=" + conf}
	t.Cleanup(func() { os.Args = origArgs })

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	if err := ag.RunWithContext(ctx); err != nil {
		t.Fatalf("expected agdb/auto to skip cleanly when data.db.user.dsn is absent, got: %v", err)
	}
}

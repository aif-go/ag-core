package auto_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aif-go/ag-core/ag"
	_ "github.com/aif-go/ag-core/contribute/agnacos/auto"
)

func TestAutoBlankImportRegistersNacosStagedModule(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "app.yml")
	if err := os.WriteFile(conf, []byte("nacos:\n  config:\n    enable: false\n  naming:\n    enable: false\n"), 0o600); err != nil {
		t.Fatalf("write temp app.yml failed: %v", err)
	}
	origArgs := os.Args
	os.Args = []string{"testbin", "-Dapp.conf=" + conf}
	t.Cleanup(func() { os.Args = origArgs })

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	if err := ag.RunWithContext(ctx); err != nil {
		t.Fatalf("ag.RunWithContext with agnacos/auto failed: %v", err)
	}
}

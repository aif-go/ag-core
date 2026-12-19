package ag_crypto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveKeyRef(t *testing.T) {
	t.Setenv("AG_TEST_KEY", "  my-secret-key\n")
	got, err := ResolveKeyRef("env:AG_TEST_KEY")
	if err != nil || got != "my-secret-key" {
		t.Fatalf("env resolve got=%q err=%v", got, err)
	}

	if _, err := ResolveKeyRef("env:AG_MISSING_KEY_XYZ"); err == nil {
		t.Fatalf("expected error for missing env key")
	}

	keyFile := filepath.Join(t.TempDir(), "sm4.key")
	if err := os.WriteFile(keyFile, []byte("file-key-001\n"), 0o600); err != nil {
		t.Fatalf("write temp key file failed: %v", err)
	}
	gotFile, err := ResolveKeyRef("file:" + keyFile)
	if err != nil || gotFile != "file-key-001" {
		t.Fatalf("file resolve got=%q err=%v", gotFile, err)
	}

	if _, err := ResolveKeyRef("kms://vault/key/v1"); err == nil || !strings.Contains(err.Error(), "kms") {
		t.Fatalf("expected kms placeholder error, got %v", err)
	}

	lit, err := ResolveKeyRef("plain-literal")
	if err != nil || lit != "plain-literal" {
		t.Fatalf("literal resolve got=%q err=%v", lit, err)
	}
}

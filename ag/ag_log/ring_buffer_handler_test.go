package ag_log

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestRingBufferHandlerAndFlush(t *testing.T) {
	ring := NewRingBufferHandler(3, slog.LevelDebug)
	l := slog.New(ring).With("stage", "boot")

	l.Info("msg-1")
	l.Info("msg-2")
	l.Info("msg-3")
	l.Info("msg-4") // 超过容量 3，覆盖 msg-1

	if ring.Dropped() != 1 {
		t.Fatalf("expected 1 dropped record, got %d", ring.Dropped())
	}

	var out bytes.Buffer
	target := slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelInfo})
	n, err := ring.FlushTo(context.Background(), target)
	if err != nil {
		t.Fatalf("FlushTo failed: %v", err)
	}
	if n != 3 {
		t.Fatalf("expected 3 flushed records, got %d", n)
	}

	text := out.String()
	if strings.Contains(text, "msg-1") {
		t.Fatalf("expected msg-1 to be evicted, got: %s", text)
	}
	for _, want := range []string{"msg-2", "msg-3", "msg-4", "stage=boot"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in flushed output, got: %s", want, text)
		}
	}
}

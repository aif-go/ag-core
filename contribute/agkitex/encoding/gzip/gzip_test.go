package gzip

import (
	"bytes"
	stdgzip "compress/gzip"
	"io"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/pkg/remote/codec/protobuf/encoding"
)

func TestGzipCompressorRoundTripAndPoolReuse(t *testing.T) {
	RegisterGzipCompressor()
	// Idempotent call should keep working
	RegisterGzipCompressor()

	comp := encoding.GetCompressor(Name)
	if comp == nil {
		t.Fatalf("expected compressor %q to be registered", Name)
	}
	if comp.Name() != Name {
		t.Fatalf("expected compressor name %q, got %q", Name, comp.Name())
	}

	ds, ok := comp.(interface{ DecompressedSize([]byte) int })
	if !ok {
		t.Fatalf("expected compressor to implement DecompressedSize")
	}
	if got := ds.DecompressedSize([]byte{1, 2, 3}); got != -1 {
		t.Fatalf("expected -1 for short buffer, got %d", got)
	}

	// Run multiple rounds to exercise sync.Pool reuse for both writer and reader.
	for i := 0; i < 5; i++ {
		payload := []byte(strings.Repeat("hello-agkitex-gzip-", 64))
		var compressed bytes.Buffer

		wc, err := comp.Compress(&compressed)
		if err != nil {
			t.Fatalf("round %d: Compress error: %v", i, err)
		}
		if _, err := wc.Write(payload); err != nil {
			t.Fatalf("round %d: Write error: %v", i, err)
		}
		if err := wc.Close(); err != nil {
			t.Fatalf("round %d: Close error: %v", i, err)
		}

		if compressed.Len() >= len(payload) {
			t.Fatalf("round %d: expected compressed payload (%d) to be smaller than original (%d)", i, compressed.Len(), len(payload))
		}
		if gotSize := ds.DecompressedSize(compressed.Bytes()); gotSize != len(payload) {
			t.Fatalf("round %d: expected DecompressedSize=%d, got %d", i, len(payload), gotSize)
		}

		rc, err := comp.Decompress(bytes.NewReader(compressed.Bytes()))
		if err != nil {
			t.Fatalf("round %d: Decompress error: %v", i, err)
		}
		decompressed, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("round %d: ReadAll error: %v", i, err)
		}
		if !bytes.Equal(decompressed, payload) {
			t.Fatalf("round %d: decompressed payload mismatch", i)
		}
	}
}

func TestSetLevel(t *testing.T) {
	if err := SetLevel(stdgzip.HuffmanOnly); err == nil {
		t.Fatalf("expected error for invalid level HuffmanOnly")
	}
	if err := SetLevel(stdgzip.BestCompression + 1); err == nil {
		t.Fatalf("expected error for level > BestCompression")
	}
	if err := SetLevel(stdgzip.BestSpeed); err != nil {
		t.Fatalf("unexpected error from SetLevel(BestSpeed): %v", err)
	}
	t.Cleanup(func() {
		_ = SetLevel(stdgzip.DefaultCompression)
	})

	// RegisterGzipCompressor after SetLevel must be idempotent and still compress/decompress properly.
	RegisterGzipCompressor()

	comp := encoding.GetCompressor(Name)
	payload := []byte(strings.Repeat("level-test-payload-", 32))
	var buf bytes.Buffer
	wc, err := comp.Compress(&buf)
	if err != nil {
		t.Fatalf("Compress error: %v", err)
	}
	if _, err := wc.Write(payload); err != nil {
		t.Fatalf("Write error: %v", err)
	}
	if err := wc.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	r, err := comp.Decompress(&buf)
	if err != nil {
		t.Fatalf("Decompress error: %v", err)
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll error: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("decompressed data mismatch after SetLevel")
	}
}

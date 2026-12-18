// Package gzip implements and registers the gzip compressor for Kitex gRPC.
//
// # Experimental
//
// Notice: This package is EXPERIMENTAL and may be changed or removed in a
// later release.
package gzip

import (
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"sync"

	"github.com/cloudwego/kitex/pkg/remote/codec/protobuf/encoding"
)

// Name is the name registered for the gzip compressor.
const Name = "gzip"

var mu sync.Mutex

// RegisterGzipCompressor registers the gzip compressor into Kitex protobuf encoding registry.
// Calling RegisterGzipCompressor multiple times is idempotent and preserves any level configured via SetLevel.
func RegisterGzipCompressor() {
	mu.Lock()
	defer mu.Unlock()

	if _, ok := encoding.GetCompressor(Name).(*compressor); ok {
		return
	}
	registerLocked(gzip.DefaultCompression)
}

func registerLocked(level int) *compressor {
	c := &compressor{}
	c.poolCompressor = newWriterPool(&c.poolCompressor, level)
	encoding.RegisterCompressor(c)
	return c
}

func newWriterPool(pool *sync.Pool, level int) sync.Pool {
	return sync.Pool{
		New: func() interface{} {
			w, err := gzip.NewWriterLevel(io.Discard, level)
			if err != nil {
				panic(err)
			}
			return &writer{Writer: w, pool: pool}
		},
	}
}

type writer struct {
	*gzip.Writer
	pool *sync.Pool
}

// SetLevel updates the registered gzip compressor to use the compression level specified (gzip.HuffmanOnly is not supported).
// If the gzip compressor has not been registered yet, SetLevel registers it with the specified level.
//
// The error returned will be nil if the specified level is valid.
func SetLevel(level int) error {
	if level < gzip.DefaultCompression || level > gzip.BestCompression {
		return fmt.Errorf("grpc: invalid gzip compression level: %d", level)
	}

	mu.Lock()
	defer mu.Unlock()

	c, ok := encoding.GetCompressor(Name).(*compressor)
	if !ok {
		registerLocked(level)
		return nil
	}
	c.poolCompressor = newWriterPool(&c.poolCompressor, level)
	return nil
}

func (c *compressor) Compress(w io.Writer) (io.WriteCloser, error) {
	z := c.poolCompressor.Get().(*writer)
	z.Writer.Reset(w)
	return z, nil
}

func (z *writer) Close() error {
	defer z.pool.Put(z)
	return z.Writer.Close()
}

type reader struct {
	*gzip.Reader
	pool *sync.Pool
}

func (c *compressor) Decompress(r io.Reader) (io.Reader, error) {
	z, inPool := c.poolDecompressor.Get().(*reader)
	if !inPool {
		newZ, err := gzip.NewReader(r)
		if err != nil {
			return nil, err
		}
		return &reader{Reader: newZ, pool: &c.poolDecompressor}, nil
	}
	if err := z.Reset(r); err != nil {
		c.poolDecompressor.Put(z)
		return nil, err
	}
	return z, nil
}

func (z *reader) Read(p []byte) (n int, err error) {
	n, err = z.Reader.Read(p)
	if err == io.EOF {
		z.pool.Put(z)
	}
	return n, err
}

// DecompressedSize returns the uncompressed byte length from the last four bytes of a gzip payload per RFC1952.
// gRPC has a max message size of 2GB so wraparound modulo 2^32 does not apply.
func (c *compressor) DecompressedSize(buf []byte) int {
	last := len(buf)
	if last < 4 {
		return -1
	}
	return int(binary.LittleEndian.Uint32(buf[last-4 : last]))
}

func (c *compressor) Name() string {
	return Name
}

type compressor struct {
	poolCompressor   sync.Pool
	poolDecompressor sync.Pool
}

package ag_log

import (
	"context"
	"log/slog"
	"sync"
)

const defaultRingBufferCapacity = 2048

type bufferedRecord struct {
	record slog.Record
	attrs  []slog.Attr
	groups []string
}

type ringState struct {
	mu       sync.Mutex
	capacity int
	buf      []bufferedRecord
	head     int
	count    int
	dropped  int
}

// RingBufferHandler 是有容量上限的内存环形日志缓冲处理器，
// 用于在 bootstrap 真实日志器就绪前暂存日志，就绪后统一 flush 到目标 Handler。
type RingBufferHandler struct {
	state  *ringState
	level  slog.Leveler
	attrs  []slog.Attr
	groups []string
}

// NewRingBufferHandler 创建指定容量的环形日志缓冲处理器。
func NewRingBufferHandler(capacity int, level slog.Leveler) *RingBufferHandler {
	if capacity <= 0 {
		capacity = defaultRingBufferCapacity
	}
	if level == nil {
		level = slog.LevelDebug
	}
	return &RingBufferHandler{
		state: &ringState{
			capacity: capacity,
			buf:      make([]bufferedRecord, capacity),
		},
		level: level,
	}
}

func (h *RingBufferHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *RingBufferHandler) Handle(_ context.Context, r slog.Record) error {
	s := h.state
	s.mu.Lock()
	defer s.mu.Unlock()

	rec := bufferedRecord{
		record: r.Clone(),
		attrs:  append([]slog.Attr(nil), h.attrs...),
		groups: append([]string(nil), h.groups...),
	}
	if s.count < s.capacity {
		idx := (s.head + s.count) % s.capacity
		s.buf[idx] = rec
		s.count++
	} else {
		s.buf[s.head] = rec
		s.head = (s.head + 1) % s.capacity
		s.dropped++
	}
	return nil
}

func (h *RingBufferHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	return &RingBufferHandler{
		state:  h.state,
		level:  h.level,
		attrs:  append(append([]slog.Attr(nil), h.attrs...), attrs...),
		groups: append([]string(nil), h.groups...),
	}
}

func (h *RingBufferHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &RingBufferHandler{
		state:  h.state,
		level:  h.level,
		attrs:  append([]slog.Attr(nil), h.attrs...),
		groups: append(append([]string(nil), h.groups...), name),
	}
}

// Records 按时间顺序返回当前缓冲区中保留的日志记录副本。
func (h *RingBufferHandler) Records() []slog.Record {
	s := h.state
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]slog.Record, 0, s.count)
	for i := 0; i < s.count; i++ {
		idx := (s.head + i) % s.capacity
		out = append(out, s.buf[idx].record.Clone())
	}
	return out
}

// Dropped 返回因超出环形缓冲区容量而被覆盖的日志条数。
func (h *RingBufferHandler) Dropped() int {
	s := h.state
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// FlushTo 将缓冲中的所有日志按顺序刷入 targetHandler，返回刷出的条数。
func (h *RingBufferHandler) FlushTo(ctx context.Context, target slog.Handler) (int, error) {
	if target == nil {
		return 0, nil
	}
	s := h.state
	s.mu.Lock()
	snapshot := make([]bufferedRecord, 0, s.count)
	for i := 0; i < s.count; i++ {
		idx := (s.head + i) % s.capacity
		snapshot = append(snapshot, s.buf[idx])
	}
	s.head = 0
	s.count = 0
	s.mu.Unlock()

	flushed := 0
	for _, item := range snapshot {
		dst := target
		for _, g := range item.groups {
			dst = dst.WithGroup(g)
		}
		if len(item.attrs) > 0 {
			dst = dst.WithAttrs(item.attrs)
		}
		if !dst.Enabled(ctx, item.record.Level) {
			continue
		}
		if err := dst.Handle(ctx, item.record); err != nil {
			return flushed, err
		}
		flushed++
	}
	return flushed, nil
}

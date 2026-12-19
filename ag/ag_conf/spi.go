package ag_conf

import (
	"context"
	"errors"
	"fmt"

	"github.com/aif-go/ag-core/ag/ag_conf/reader"
	"github.com/aif-go/ag-core/ag/ag_ext"
)

// ErrWatchNotSupported 表示配置源实现不支持运行期监听变更。
var ErrWatchNotSupported = errors.New("config source watch not supported")

// AnchorPosition 描述配置源相对于锚点的插入位置。
type AnchorPosition int

const (
	AnchorBefore AnchorPosition = iota
	AnchorAfter
)

// SourceRef 描述配置中心的一份拉取工单（提供方、业务标识、锚点、同锚点顺序与是否必选）。
type SourceRef struct {
	Provider   string
	BusinessID string
	Anchor     string
	Position   AnchorPosition
	Order      int
	Optional   bool
	Meta       map[string]any
}

// RawConfigSource 是配置中心加载返回的裸数据单元，由框架统一完成格式解析、解密与插入。
type RawConfigSource struct {
	Name   string
	Format string
	Data   []byte
	Source map[string]any
}

// ToPropertySource 将裸配置源解析并扁平化为标准 MapPropertySource。
func (r RawConfigSource) ToPropertySource() (IPropertySource, error) {
	if r.Name == "" {
		return nil, fmt.Errorf("raw config source name is empty")
	}
	if r.Source != nil {
		return &MapPropertySource{
			NamedPropertySource: NamedPropertySource{Name: r.Name},
			Source:              r.Source,
		}, nil
	}
	if len(r.Data) == 0 {
		return &MapPropertySource{
			NamedPropertySource: NamedPropertySource{Name: r.Name},
			Source:              map[string]any{},
		}, nil
	}
	rd, ok := reader.Readers[r.Format]
	if !ok {
		return nil, fmt.Errorf("config format %q not supported for source %s", r.Format, r.Name)
	}
	parsed, err := rd(r.Data)
	if err != nil {
		return nil, fmt.Errorf("parse config source %s (%s): %w", r.Name, r.Format, err)
	}
	flat, err := ag_ext.GetFlattenedMap(parsed)
	if err != nil {
		return nil, fmt.Errorf("flatten config source %s: %w", r.Name, err)
	}
	return &MapPropertySource{
		NamedPropertySource: NamedPropertySource{Name: r.Name},
		Source:              flat,
	}, nil
}

// ConfigBinder 提供只读结构体配置绑定能力（BootstrapBinder 与 ag_conf.IBinder 均满足此接口）。
type ConfigBinder interface {
	Bind(i any, name ...string) error
}

// ConfigSourceProvider 定义配置中心 SPI：
// 框架负责格式解析、幂等解密、按 Anchor/Order 插入及必选/可选语义；
// Provider 自身负责连接、重试/降级与返回裸配置数据。
type ConfigSourceProvider interface {
	Name() string
	DiscoverRefs(binder ConfigBinder) ([]SourceRef, error)
	Load(ctx context.Context, ref SourceRef) ([]RawConfigSource, error)
	Watch(ctx context.Context, refs []SourceRef, onChange ChangePropertySources) error
}

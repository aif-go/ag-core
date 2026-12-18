package config

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/aif-go/ag-core/ag/ag_conf"
	"github.com/nacos-group/nacos-sdk-go/clients/config_client"
	"github.com/nacos-group/nacos-sdk-go/vo"
)

const nacosProviderName = "nacos"

// NacosSourceProvider 实现 ag_conf.ConfigSourceProvider SPI，
// 在 bootstrap 阶段拉取 Nacos 配置并在主容器阶段复用同一 IConfigClient 启动 Watch。
type NacosSourceProvider struct {
	mu     sync.Mutex
	props  *NacosConfigProperties
	client config_client.IConfigClient
}

// NewNacosSourceProvider 创建 NacosSourceProvider。
func NewNacosSourceProvider() *NacosSourceProvider {
	return &NacosSourceProvider{}
}

func (p *NacosSourceProvider) Name() string {
	return nacosProviderName
}

func (p *NacosSourceProvider) DiscoverRefs(binder ag_conf.ConfigBinder) ([]ag_conf.SourceRef, error) {
	props := defaultNacosConfigProperties()
	if err := binder.Bind(props, NacosConfigPropertiesPrefix); err != nil {
		return nil, fmt.Errorf("nacos discover refs bind config: %w", err)
	}
	p.mu.Lock()
	p.props = props
	p.mu.Unlock()

	if !props.Enable {
		slog.Info("nacos remote config is disable")
		return nil, nil
	}
	if len(props.DataIDs) == 0 {
		slog.Info("nacos remote config dataids is empty")
		return nil, nil
	}

	refs := make([]ag_conf.SourceRef, 0, len(props.DataIDs))
	for i, d := range props.DataIDs {
		if d.DataID == "" {
			return nil, fmt.Errorf("nacos config must config dataid value")
		}
		if d.Group == "" {
			return nil, fmt.Errorf("nacos config must config group value")
		}
		dCopy := d
		refs = append(refs, ag_conf.SourceRef{
			Provider:   nacosProviderName,
			BusinessID: fmt.Sprintf("%s/%s", d.Group, d.DataID),
			Anchor:     ag_conf.SourceKeySystemEnvironment,
			Position:   ag_conf.AnchorAfter,
			Order:      i,
			Optional:   false,
			Meta: map[string]any{
				"dataIDInfo": dCopy,
			},
		})
	}
	return refs, nil
}

func (p *NacosSourceProvider) ensureClient() (config_client.IConfigClient, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client != nil {
		return p.client, nil
	}
	cli, err := NewNacosConfigClient(p.props)
	if err != nil {
		return nil, err
	}
	p.client = cli
	return cli, nil
}

func (p *NacosSourceProvider) Load(_ context.Context, ref ag_conf.SourceRef) ([]ag_conf.RawConfigSource, error) {
	d, ok := ref.Meta["dataIDInfo"].(DataIDInfo)
	if !ok {
		return nil, fmt.Errorf("nacos load missing dataIDInfo meta for %s", ref.BusinessID)
	}
	cli, err := p.ensureClient()
	if err != nil {
		return nil, fmt.Errorf("nacos init client: %w", err)
	}
	if cli == nil {
		return nil, nil
	}

	content, err := cli.GetConfig(vo.ConfigParam{
		DataId: d.DataID,
		Group:  d.Group,
	})
	if err != nil {
		return nil, fmt.Errorf("dataId:%s Group:%s get config error: %w", d.DataID, d.Group, err)
	}
	if content == "" {
		slog.Info("nacos config is empty", "dataId", d.DataID, "group", d.Group)
		return nil, nil
	}

	return []ag_conf.RawConfigSource{
		{
			Name:   getSourceKey(&d),
			Format: d.Type,
			Data:   []byte(content),
		},
	}, nil
}

func (p *NacosSourceProvider) Watch(ctx context.Context, refs []ag_conf.SourceRef, onChange ag_conf.ChangePropertySources) error {
	cli, err := p.ensureClient()
	if err != nil {
		return err
	}
	if cli == nil {
		return nil
	}
	for _, ref := range refs {
		d, ok := ref.Meta["dataIDInfo"].(DataIDInfo)
		if !ok || !d.AutoRefresh {
			continue
		}
		dCopy := d
		watcher := NewNacosConfigWatcher(&dCopy, cli)
		watcher.Start(ctx, onChange)
	}
	return nil
}

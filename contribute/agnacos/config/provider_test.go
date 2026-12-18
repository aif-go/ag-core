package config

import (
	"testing"

	"github.com/aif-go/ag-core/ag/ag_conf"
)

func TestNacosSourceProviderDiscoverRefs(t *testing.T) {
	_, binder, err := ag_conf.NewTestBinderFromMap(map[string]any{
		"nacos.config.enable":              "true",
		"nacos.config.dataids[0].dataid":   "app.yaml",
		"nacos.config.dataids[0].group":    "DEFAULT_GROUP",
		"nacos.config.dataids[0].type":     "yaml",
		"nacos.config.dataids[1].dataid":   "extra.yaml",
		"nacos.config.dataids[1].group":    "BIZ",
		"nacos.config.dataids[1].type":     "yaml",
		"nacos.config.dataids[1].autorefresh": "true",
	})
	if err != nil {
		t.Fatalf("NewTestBinderFromMap failed: %v", err)
	}

	p := NewNacosSourceProvider()
	refs, err := p.DiscoverRefs(binder)
	if err != nil {
		t.Fatalf("DiscoverRefs failed: %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("expected 2 refs, got %d", len(refs))
	}
	if refs[0].BusinessID != "DEFAULT_GROUP/app.yaml" || refs[1].BusinessID != "BIZ/extra.yaml" {
		t.Fatalf("unexpected refs: %+v", refs)
	}

	// 关闭时应返回空列表且不报错
	_, offBinder, _ := ag_conf.NewTestBinderFromMap(map[string]any{
		"nacos.config.enable": "false",
	})
	offRefs, err := p.DiscoverRefs(offBinder)
	if err != nil || len(offRefs) != 0 {
		t.Fatalf("expected nil refs when disabled, got refs=%v err=%v", offRefs, err)
	}
}

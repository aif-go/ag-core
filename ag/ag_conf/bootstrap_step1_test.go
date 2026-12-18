package ag_conf

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/aif-go/ag-core/ag/ag_crypto"
)

func TestDecryptPropertySourcesIdempotentAndStrict(t *testing.T) {
	env, err := NewStandardEnvironment()
	if err != nil {
		t.Fatalf("NewStandardEnvironment failed: %v", err)
	}
	env.GetPropertySources().AddLast(newTestSource("[LOCAL]-app.yml", map[string]any{
		"db.password": "{cipher}MTIzNDU2",
		"db.user":     "admin",
	}))

	// 非严格模式：允许无算法名密文走默认 base64，并记录审计键名；重复调用幂等
	for i := 0; i < 3; i++ {
		audit, err := DecryptPropertySources(env, DecryptOptions{Strict: false})
		if err != nil {
			t.Fatalf("round %d unexpected err: %v", i, err)
		}
		if len(audit.LegacyKeys) != 1 || audit.LegacyKeys[0] != "db.password" {
			t.Fatalf("round %d unexpected legacy keys: %+v", i, audit.LegacyKeys)
		}
		if got := env.GetProperty("db.password"); got != "123456" {
			t.Fatalf("round %d expected decrypted password 123456, got %q", i, got)
		}
	}

	// 严格模式：遇到无算法名密文必须报错
	_, err = DecryptPropertySources(env, DecryptOptions{Strict: true})
	if err == nil || !strings.Contains(err.Error(), "strict mode") {
		t.Fatalf("expected strict mode error, got %v", err)
	}
}

func TestExplainKeyTraceNoValueLeak(t *testing.T) {
	env, err := NewStandardEnvironment()
	if err != nil {
		t.Fatalf("NewStandardEnvironment failed: %v", err)
	}
	env.GetPropertySources().AddLast(newTestSource("[LOCAL]-app.yml", map[string]any{
		"app.secret": "{cipher}MTIzNDU2",
	}))
	if _, err := DecryptPropertySources(env, DecryptOptions{}); err != nil {
		t.Fatalf("DecryptPropertySources failed: %v", err)
	}

	trace := env.Explain("app.secret")
	if !trace.Found || !trace.IsDecrypted {
		t.Fatalf("expected trace Found=true IsDecrypted=true, got %+v", trace)
	}
	if !strings.HasPrefix(trace.SourceName, SourceKeyDecryptPrefix) {
		t.Fatalf("expected decrypted source name, got %q", trace.SourceName)
	}
	if len(trace.Candidates) < 2 {
		t.Fatalf("expected >= 2 candidates (decrypt + raw), got %+v", trace.Candidates)
	}
}

func TestUpsertSourcePairAtomicConcurrency(t *testing.T) {
	env, err := NewStandardEnvironment()
	if err != nil {
		t.Fatalf("NewStandardEnvironment failed: %v", err)
	}
	wm := NewWatcherManagerInstance(env)

	rawName := "[NACOS]-DEFAULT_GROUP_app.yaml"
	initRaw := newTestSource(rawName, map[string]any{"k": "{cipher}MTIz"})
	initDec, _, err := BuildDecryptForPropertySourceWithRegistry(initRaw, ag_crypto.DefaultRegistry(), DecryptOptions{})
	if err != nil {
		t.Fatalf("initial decrypt failed: %v", err)
	}
	if err := env.GetPropertySources().UpsertSourcePair(initRaw, initDec); err != nil {
		t.Fatalf("initial upsert failed: %v", err)
	}

	var stop atomic.Bool
	var leaked atomic.Bool
	var wg sync.WaitGroup

	// 并发读协程：不断读取动态新增的密文键，绝不允许读到 {cipher} 原文
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				for idx := 0; idx < 20; idx++ {
					val := env.GetProperty(fmt.Sprintf("secret.%d", idx))
					if strings.HasPrefix(val, "{cipher}") {
						leaked.Store(true)
						return
					}
				}
			}
		}()
	}

	// 写入协程：模拟 20 次热刷新，每次新增一个密文键
	for round := 0; round < 20; round++ {
		m := map[string]any{"k": "{cipher}MTIz"}
		for j := 0; j <= round; j++ {
			m[fmt.Sprintf("secret.%d", j)] = "{cipher}MTIzNDU2"
		}
		nextRaw := newTestSource(rawName, m)
		wm.doRefreshPropertySource([]IPropertySource{nextRaw})
	}
	stop.Store(true)
	wg.Wait()

	if leaked.Load() {
		t.Fatalf("concurrent reader observed raw {cipher} ciphertext during refresh")
	}
	if got := env.GetProperty("secret.19"); got != "123456" {
		t.Fatalf("expected final decrypted secret.19=123456, got %q", got)
	}
}

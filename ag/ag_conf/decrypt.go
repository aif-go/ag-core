package ag_conf

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/aif-go/ag-core/ag/ag_crypto"
	"github.com/aif-go/ag-core/ag/ag_crypto/protocol"
)

// DecryptOptions 控制属性源解密行为。
type DecryptOptions struct {
	// Registry 使用的加密器注册表；为 nil 时回退至 ag_crypto.DefaultRegistry()。
	Registry *ag_crypto.EncryptorRegistry
	// Strict 为 true 时，遇到未指定算法名的密文（如 {cipher}xxxx）直接报错；为 false 时走默认加密器并记录审计键名。
	Strict bool
	// SourcePrefixFilter 若非空，仅处理名称以任意给定前缀开头的属性源；为空时处理全部非解密属性源。
	SourcePrefixFilter []string
}

// DecryptAudit 记录解密过程中的审计信息。
type DecryptAudit struct {
	// LegacyKeys 记录了未显式指定算法名而走默认加密器解密的配置键（去重排序）。
	LegacyKeys []string
}

// DecryptPropertySources 对环境中所有匹配的非解密属性源执行一次幂等全量解密，
// 并将生成的解密副本通过 UpsertSourcePair 原子写入每个原属性源之前。
func DecryptPropertySources(env IConfigurableEnvironment, opts DecryptOptions) (*DecryptAudit, error) {
	if env == nil {
		return nil, fmt.Errorf("env is nil")
	}
	pss := env.GetPropertySources()
	if pss == nil {
		return nil, fmt.Errorf("env getPropertySources is nil")
	}

	reg := opts.Registry
	if reg == nil {
		reg = ag_crypto.DefaultRegistry()
	}

	legacySet := make(map[string]struct{})
	snapshot := pss.GetPropertySources()
	for i := len(snapshot) - 1; i >= 0; i-- {
		ps := snapshot[i]
		psname := ps.GetName()
		if strings.HasPrefix(psname, SourceKeyDecryptPrefix) {
			continue
		}
		if !matchesAnyPrefix(psname, opts.SourcePrefixFilter) {
			continue
		}

		dsource, legacyKeys, err := BuildDecryptForPropertySourceWithRegistry(ps, reg, opts)
		if err != nil {
			return nil, err
		}
		for _, k := range legacyKeys {
			legacySet[k] = struct{}{}
		}
		if err := pss.UpsertSourcePair(ps, dsource); err != nil {
			return nil, fmt.Errorf("upsert decrypted source for %s: %w", psname, err)
		}
	}

	audit := &DecryptAudit{}
	for k := range legacySet {
		audit.LegacyKeys = append(audit.LegacyKeys, k)
	}
	sort.Strings(audit.LegacyKeys)
	return audit, nil
}

func matchesAnyPrefix(name string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// DecryptLocalConfig 遍历 local 配置，做解密处理。
// Deprecated: use DecryptPropertySources with explicit DecryptOptions.
func DecryptLocalConfig(env IConfigurableEnvironment) error {
	_, err := DecryptPropertySources(env, DecryptOptions{
		SourcePrefixFilter: []string{SourceKeyLocalPrefix},
	})
	return err
}

// CreateOrUpdateDecryptForPropertySource 为指定属性源生成并插入解密副本源。
func CreateOrUpdateDecryptForPropertySource(env IConfigurableEnvironment, ps IPropertySource) error {
	pss := env.GetPropertySources()
	if pss == nil {
		return fmt.Errorf("env getPropertySources is nil")
	}

	dsource, _, err := BuildDecryptForPropertySourceWithRegistry(ps, ag_crypto.DefaultRegistry(), DecryptOptions{})
	if err != nil {
		slog.Error("decrypt config", "err", err)
		return err
	}

	if err := pss.UpsertSourcePair(ps, dsource); err != nil {
		slog.Error("decrypt config", "err", err)
		return err
	}
	return nil
}

// BuildDecryptForPropertySource 使用进程默认注册表为单个属性源构建解密副本。
func BuildDecryptForPropertySource(ps IPropertySource) (*MapPropertySource, error) {
	dsource, _, err := BuildDecryptForPropertySourceWithRegistry(ps, ag_crypto.DefaultRegistry(), DecryptOptions{})
	return dsource, err
}

// BuildDecryptForPropertySourceWithRegistry 使用指定注册表和选项为单个属性源构建解密副本。
func BuildDecryptForPropertySourceWithRegistry(ps IPropertySource, reg *ag_crypto.EncryptorRegistry, opts DecryptOptions) (*MapPropertySource, []string, error) {
	psname := ps.GetName()
	if strings.HasPrefix(psname, SourceKeyDecryptPrefix) {
		return nil, nil, fmt.Errorf("decrypt config err source:%s, name:%s is already decrypt", psname, psname)
	}
	if reg == nil {
		reg = ag_crypto.DefaultRegistry()
	}

	decryptSource := make(map[string]any)
	var legacyKeys []string
	source := ps.GetSource()

	for key, value := range source {
		ciphertext, ok := value.(string)
		if !ok {
			continue
		}

		ref, isCipher, err := protocol.Parse(ciphertext)
		if err != nil {
			return nil, nil, fmt.Errorf("decrypt config err source:%s, key:%s: %w", psname, key, err)
		}
		if !isCipher {
			continue
		}
		var enc ag_crypto.ITextEncryptor
		if ref.Name == "" {
			if opts.Strict {
				return nil, nil, fmt.Errorf("decrypt config err source:%s, key:%s: strict mode forbids unnamed cipher", psname, key)
			}
			legacyKeys = append(legacyKeys, key)
			enc = reg.Default()
			if enc == nil {
				return nil, nil, fmt.Errorf("decrypt config err source:%s, key:%s: no default encryptor", psname, key)
			}
		} else {
			resolved, rerr := reg.Resolve(ref.Name, ref.KeyID)
			if rerr != nil {
				return nil, nil, fmt.Errorf("decrypt config err source:%s, key:%s, encryptor:%s/%s: %w",
					psname, key, ref.Name, ref.KeyID, rerr)
			}
			enc = resolved
		}
		plaintext, err := enc.Decrypt(ref.Payload)
		if err != nil {
			return nil, nil, fmt.Errorf("decrypt config err source:%s, key:%s, encryptor:%s/%s: %w",
				psname, key, ref.Name, ref.KeyID, err)
		}
		decryptSource[key] = plaintext
	}

	dsource := &MapPropertySource{
		NamedPropertySource: NamedPropertySource{
			Name: fmt.Sprintf("%s_%s", SourceKeyDecryptPrefix, psname),
		},
		Source: decryptSource,
	}

	return dsource, legacyKeys, nil
}

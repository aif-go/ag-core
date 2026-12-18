package ag_conf

import "strings"

// PropertyCandidate 描述参与某个配置键解析的候选属性源（仅包含来源元信息，严禁包含属性值）。
type PropertyCandidate struct {
	SourceName string
	IsDecrypt  bool
}

// PropertyTrace 描述单个配置键的最终来源追溯结果（严禁包含明文或密文 Value）。
type PropertyTrace struct {
	Key         string
	Found       bool
	SourceName  string
	IsDecrypted bool
	Candidates  []PropertyCandidate
}

// Explain 返回指定键在当前属性源集合中的最终生效来源与被覆盖候选源列表（按优先级从高到低）。
func (pspr *PropertySourcesPropertyResolver) Explain(key string) PropertyTrace {
	trace := PropertyTrace{Key: key}
	if pspr.PropertySources == nil || key == "" {
		return trace
	}
	pslist := pspr.PropertySources.GetPropertySources()
	for _, ps := range pslist {
		if getPropertyFold(key, ps) != nil {
			isDec := strings.HasPrefix(ps.GetName(), SourceKeyDecryptPrefix)
			cand := PropertyCandidate{
				SourceName: ps.GetName(),
				IsDecrypt:  isDec,
			}
			trace.Candidates = append(trace.Candidates, cand)
			if !trace.Found {
				trace.Found = true
				trace.SourceName = ps.GetName()
				trace.IsDecrypted = isDec
			}
		}
	}
	return trace
}

// Explain 返回指定键在当前环境中的最终生效来源追溯结果（不包含值）。
func (e *AbstractEnvironment) Explain(key string) PropertyTrace {
	if pr, ok := e.PropertyResolver.(*PropertySourcesPropertyResolver); ok && pr != nil {
		return pr.Explain(key)
	}
	return PropertyTrace{Key: key}
}

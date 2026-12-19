package ag

import "strings"

// OnProperty 返回类似 Spring Boot @ConditionalOnProperty 的条件谓词：
//   - key: 配置键名（大小写不敏感，且会自动解析 ${...} 占位符）
//   - havingValue: 期望匹配的值（大小写不敏感）；若为空字符串，则只要配置值存在且不为 "false" 即视为匹配
//   - matchIfMissing: 当配置项未设置（且展开后为空）时的默认返回值
func OnProperty(key, havingValue string, matchIfMissing bool) func(IReadOnlyEnvironment) bool {
	return func(env IReadOnlyEnvironment) bool {
		if env == nil {
			return matchIfMissing
		}
		val := strings.TrimSpace(env.GetProperty(key))
		if val == "" {
			if !env.ContainsProperty(key) {
				return matchIfMissing
			}
			if havingValue == "" {
				return false
			}
			return strings.EqualFold("", strings.TrimSpace(havingValue))
		}
		if havingValue == "" {
			return !strings.EqualFold(val, "false")
		}
		return strings.EqualFold(val, strings.TrimSpace(havingValue))
	}
}

// OnPropertyEnabled 判断布尔开关配置（如 xxx.enable）：
//   - 当配置未设置时返回 defaultEnabled；
//   - 当配置值为 "true" / "1" / "yes" / "on" 时返回 true；
//   - 当配置值为 "false" / "0" / "no" / "off" 时返回 false。
func OnPropertyEnabled(key string, defaultEnabled bool) func(IReadOnlyEnvironment) bool {
	return func(env IReadOnlyEnvironment) bool {
		if env == nil {
			return defaultEnabled
		}
		val := strings.ToLower(strings.TrimSpace(env.GetProperty(key)))
		switch val {
		case "":
			return defaultEnabled
		case "true", "1", "yes", "on":
			return true
		case "false", "0", "no", "off":
			return false
		default:
			return defaultEnabled
		}
	}
}

// OnPropertyNotEmpty 当所有指定 key 的配置值（解析占位符后）均非空时返回 true。
func OnPropertyNotEmpty(keys ...string) func(IReadOnlyEnvironment) bool {
	return func(env IReadOnlyEnvironment) bool {
		if env == nil {
			return false
		}
		for _, k := range keys {
			if strings.TrimSpace(env.GetProperty(k)) == "" {
				return false
			}
		}
		return len(keys) > 0
	}
}

// AnyPropertyNotEmpty 当任意一个指定 key 的配置值（解析占位符后）非空时返回 true。
func AnyPropertyNotEmpty(keys ...string) func(IReadOnlyEnvironment) bool {
	return func(env IReadOnlyEnvironment) bool {
		if env == nil {
			return false
		}
		for _, k := range keys {
			if strings.TrimSpace(env.GetProperty(k)) != "" {
				return true
			}
		}
		return false
	}
}

// AllConditions 组合多个条件谓词，全部满足时返回 true（逻辑与）。
func AllConditions(preds ...func(IReadOnlyEnvironment) bool) func(IReadOnlyEnvironment) bool {
	return func(env IReadOnlyEnvironment) bool {
		for _, p := range preds {
			if p != nil && !p(env) {
				return false
			}
		}
		return true
	}
}

// AnyCondition 组合多个条件谓词，任意一个满足时返回 true（逻辑或）。
func AnyCondition(preds ...func(IReadOnlyEnvironment) bool) func(IReadOnlyEnvironment) bool {
	return func(env IReadOnlyEnvironment) bool {
		for _, p := range preds {
			if p == nil || p(env) {
				return true
			}
		}
		return false
	}
}

package ag_crypto

import (
	"fmt"
	"os"
	"strings"
)

// ResolveKeyRef 解析密钥引用字符串：
//   - "env:VAR_NAME" 读取环境变量 VAR_NAME；不存在或为空时返回明确错误
//   - "file:/path/to/key" 读取本地文件并 TrimSpace 去除末尾换行；文件不存在或为空时返回明确错误
//   - "kms://..." 预留扩展位，当前明确返回未装载 KMS Provider 错误
//   - 其他不带受支持前缀的值视为字面量直接返回
func ResolveKeyRef(ref string) (string, error) {
	switch {
	case strings.HasPrefix(ref, "env:"):
		envName := strings.TrimSpace(strings.TrimPrefix(ref, "env:"))
		if envName == "" {
			return "", fmt.Errorf("agcrypto keyref: empty env variable name in %q", ref)
		}
		val, ok := os.LookupEnv(envName)
		if !ok || strings.TrimSpace(val) == "" {
			return "", fmt.Errorf("agcrypto keyref: environment variable %q not set or empty", envName)
		}
		return strings.TrimSpace(val), nil

	case strings.HasPrefix(ref, "file:"):
		filePath := strings.TrimSpace(strings.TrimPrefix(ref, "file:"))
		if filePath == "" {
			return "", fmt.Errorf("agcrypto keyref: empty file path in %q", ref)
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("agcrypto keyref: read key file %q: %w", filePath, err)
		}
		trimmed := strings.TrimSpace(string(data))
		if trimmed == "" {
			return "", fmt.Errorf("agcrypto keyref: key file %q is empty", filePath)
		}
		return trimmed, nil

	case strings.HasPrefix(ref, "kms://"):
		return "", fmt.Errorf("agcrypto keyref: kms provider not installed for %q", ref)

	default:
		return ref, nil
	}
}

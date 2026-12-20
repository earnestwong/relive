package provider

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/davidhoo/relive/pkg/logger"
)

var (
	// markdown 代码块标记，如 ```json
	codeFencePattern = regexp.MustCompile("(?m)^```[a-zA-Z]*\\s*$")
	// 括号前的尾随逗号，如 `,}` / `, ]`
	trailingCommaPattern = regexp.MustCompile(`,\s*([}\]])`)
	// 畸形结尾，如 `,"}` / `,"]`（逗号后多了一个引号）
	strayQuotePattern = regexp.MustCompile(`,\s*"\s*([}\]])`)
)

// repairJSON 修复大模型输出 JSON 时常见的格式错误：
//  1. markdown 代码块包裹
//  2. 最后一个字段后的尾随逗号（`,}` / `,]`）
//  3. 畸形的结尾引号（`,"}` / `,"]`）
//
// 仅在直接反序列化失败时调用，避免影响本来就合法的 JSON。
func repairJSON(src string) string {
	s := strings.TrimSpace(strings.TrimPrefix(src, "\ufeff"))
	s = codeFencePattern.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)

	// 先修 `,"}` 这类结尾，再处理普通尾随逗号
	s = strayQuotePattern.ReplaceAllString(s, "$1")
	for i := 0; i < 5; i++ {
		next := trailingCommaPattern.ReplaceAllString(s, "$1")
		if next == s {
			break
		}
		s = next
	}

	return s
}

// unmarshalJSONLenient 先按原样反序列化，失败后再用 repairJSON 修复重试。
// 返回的错误保留首次解析的错误信息，便于排查真实原因。
func unmarshalJSONLenient(jsonStr string, v interface{}) error {
	err := json.Unmarshal([]byte(jsonStr), v)
	if err == nil {
		return nil
	}

	repaired := repairJSON(jsonStr)
	if repaired == jsonStr {
		return err
	}
	if retryErr := json.Unmarshal([]byte(repaired), v); retryErr == nil {
		logger.Warnf("JSON repaired before unmarshal, original error: %v", err)
		return nil
	}

	return err
}

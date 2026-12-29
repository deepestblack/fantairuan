package contract

import (
	"regexp"

	"github.com/dlclark/regexp2"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaRegexp 适配 JSON Schema 的 ECMA-262 风格正则。
// 优先使用 Go 标准库（RE2：线性时间、并发安全、无超时时钟）；仅当 pattern
// 需要回溯特性（lookahead 等）时才回退 regexp2。
type schemaRegexp struct {
	re      *regexp2.Regexp
	pattern string
}

func (r *schemaRegexp) String() string { return r.pattern }

func (r *schemaRegexp) MatchString(s string) bool {
	ok, err := r.re.MatchString(s)
	return err == nil && ok
}

func compileSchemaRegexp(pattern string) (jsonschema.Regexp, error) {
	if re, err := regexp.Compile(pattern); err == nil {
		return re, nil
	}
	re, err := regexp2.Compile(pattern, regexp2.ECMAScript)
	if err != nil {
		return nil, err
	}
	// 关闭 regexp2 超时：其全局 fastclock 在空闲后并发首批匹配存在竞态，
	// 会把合法输入误报为超时。schema 正则来自受信源，无需 ReDoS 保护。
	re.MatchTimeout = regexp2.DefaultMatchTimeout
	return &schemaRegexp{re: re, pattern: pattern}, nil
}

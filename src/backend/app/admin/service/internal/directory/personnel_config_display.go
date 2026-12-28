// 配置命令的展示与差异只面向业务核对，统一隐藏密钥、证件号和手机号。
package directory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// PolicyDifference 表示待核版本与当前有效版本的一条字段差异。
type PolicyDifference struct {
	Path   string `json:"path"`   // 字段路径，数组下标从零开始
	Before any    `json:"before"` // 当前有效版本的脱敏值
	After  any    `json:"after"`  // 待核版本的脱敏值
}

// redactedValue 是敏感字段和疑似号码的统一替代表述。
const redactedValue = "[已隐藏]"

// sensitiveText 匹配常见手机号、居民身份证号和银行卡长号片段。
var sensitiveText = regexp.MustCompile(`1[3-9][0-9]{9}|[0-9]{17}[0-9Xx]|[0-9]{16,19}`)

// sensitiveField 判断字段名是否指向密钥、证件号或手机号，业务键名保持不变。
func sensitiveField(key string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(key))
	for _, token := range []string{"secret", "seal", "matchkey", "password", "passwd", "token", "credential",
		"privatekey", "phone", "mobile", "idnumber", "identitynumber", "documentnumber", "idno",
		"密钥", "证件", "手机", "身份证", "银行卡"} {
		if strings.Contains(normalized, token) {
			return true
		}
	}
	return false
}

// decodePolicySpec 保留数字原文，拒绝尾随内容。
func decodePolicySpec(raw []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("尾随内容")
	}
	return value, nil
}

// sanitizePolicySpec 解析配置正文并返回已脱敏的展示对象。
func sanitizePolicySpec(raw []byte) (any, error) {
	value, err := decodePolicySpec(raw)
	if err != nil {
		return nil, err
	}
	return sanitizeValue("", value), nil
}

// sanitizeValue 递归隐藏敏感字段与疑似号码，保留普通业务字段。
func sanitizeValue(key string, value any) any {
	if sensitiveField(key) {
		return redactedValue
	}
	switch v := value.(type) {
	case map[string]any:
		return sanitizeMap(v)
	case []any:
		return sanitizeSlice(key, v)
	case string:
		// 文本中含疑似手机号或证件号时整串隐藏。
		if sensitiveText.MatchString(v) {
			return redactedValue
		}
		return v
	default:
		return value
	}
}

// sanitizeMap 对对象逐字段脱敏，键名决定该字段是否为敏感项。
func sanitizeMap(value map[string]any) map[string]any {
	out := make(map[string]any, len(value))
	for key, child := range value {
		out[key] = sanitizeValue(key, child)
	}
	return out
}

// sanitizeSlice 对数组逐项脱敏，元素沿用父字段的敏感性。
func sanitizeSlice(key string, value []any) []any {
	out := make([]any, len(value))
	for i, child := range value {
		out[i] = sanitizeValue(key, child)
	}
	return out
}

// policyDiff 比较两份配置，只返回变化路径，所有输出值均先脱敏。
func policyDiff(before, after []byte) ([]PolicyDifference, error) {
	left, err := decodePolicySpec(before)
	if err != nil {
		return nil, err
	}
	right, err := decodePolicySpec(after)
	if err != nil {
		return nil, err
	}
	out := make([]PolicyDifference, 0)
	cursor := diffCursor{out: &out}
	cursor.value("", "", left, right)
	return out, nil
}

// diffCursor 保存差异输出切片，避免递归方法参数超限。
type diffCursor struct {
	out *[]PolicyDifference // 差异结果，非空
}

// value 递归对比对象和数组，路径与键名共同决定脱敏范围。
func (c diffCursor) value(path, key string, before, after any) {
	if reflect.DeepEqual(before, after) {
		return
	}
	// 两侧都是对象时逐字段递归比较。
	if l, ok := before.(map[string]any); ok {
		if r, ok := after.(map[string]any); ok {
			c.mapping(path, l, r)
			return
		}
	}
	// 两侧都是数组时按下标与长度比较。
	if l, ok := before.([]any); ok {
		if r, ok := after.([]any); ok {
			c.sequence(path, key, l, r)
			return
		}
	}
	*c.out = append(*c.out, PolicyDifference{Path: path, Before: maskedLeaf(key, before), After: maskedLeaf(key, after)})
}

// mapping 按稳定键序逐项比较对象字段。
func (c diffCursor) mapping(path string, before, after map[string]any) {
	for _, key := range unionKeys(before, after) {
		childPath := key
		// 嵌套对象保留点分路径，顶层字段不加前导点。
		if path != "" {
			childPath = path + "." + key
		}
		c.value(childPath, key, before[key], after[key])
	}
}

// unionKeys 合并两侧对象键并稳定排序。
func unionKeys(before, after map[string]any) []string {
	keys := make([]string, 0, len(before)+len(after))
	seen := map[string]bool{}
	for key := range before {
		keys, seen[key] = append(keys, key), true
	}
	// 只追加后侧新增的键。
	for key := range after {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// sequence 比较共同下标并列出多余项。
func (c diffCursor) sequence(path, key string, before, after []any) {
	common := min(len(before), len(after))
	for i := 0; i < common; i++ {
		c.value(fmt.Sprintf("%s[%d]", path, i), key, before[i], after[i])
	}
	// 只保留一侧的元素按新增或删除记录。
	c.tail(diffSide{path: path, key: key, values: before, from: common})
	c.tail(diffSide{path: path, key: key, values: after, from: common, added: true})
}

// diffSide 描述数组尾部只在一侧存在的元素。
type diffSide struct {
	path   string // 所在数组路径
	key    string // 所在字段名
	values []any  // 数组全部元素
	from   int    // 两侧共同长度
	added  bool   // 是否为待核侧新增
}

// tail 列出超出共同长度的元素，沿用所在字段脱敏规则。
func (c diffCursor) tail(side diffSide) {
	for i := side.from; i < len(side.values); i++ {
		item := PolicyDifference{Path: fmt.Sprintf("%s[%d]", side.path, i)}
		// 删除值放前侧，新增值放后侧。
		if side.added {
			item.After = maskedLeaf(side.key, side.values[i])
		} else {
			item.Before = maskedLeaf(side.key, side.values[i])
		}
		*c.out = append(*c.out, item)
	}
}

// maskedLeaf 对单个叶子或聚合值执行所在字段的脱敏。
func maskedLeaf(key string, value any) any {
	if sensitiveField(key) {
		return redactedValue
	}
	return sanitizeValue(key, value)
}

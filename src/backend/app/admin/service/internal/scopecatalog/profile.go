// 核准事项中的字段用途、单据状态和流程条件整组使用，不根据对象或显示名称猜测。
package scopecatalog

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// Profile 是同一事项允许的完整业务条件，缺省字段不授予任何用途。
type Profile struct {
	Fields map[string][]string `json:"fields,omitempty"` // 字段标识映射到独立使用目的
	States []string            `json:"states"`           // 允许的单据状态
	Flow   string              `json:"flow,omitempty"`   // 限定的一种流程操作
	Node   string              `json:"node,omitempty"`   // 审批节点标识
}

// UnmarshalJSON 显式空配置不得静默降级成未配置的旧无状态事项。
func (it *Item) UnmarshalJSON(raw []byte) error {
	type plain Item
	var value plain
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&value) != nil {
		return ErrInvalid
	}
	// 区分没有 profile 和配置为 null，防止大小写别名覆盖已核准字段。
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return ErrInvalid
	}
	for k := range fields {
		if strings.EqualFold(k, "profile") && (k != "profile" || value.Profile == nil) {
			return ErrInvalid
		}
	}
	*it = Item(value)
	return nil
}

// UnmarshalJSON 精确验证授权条件内的字段，拒绝同名大小写变体及显式空值。
func (p *Profile) UnmarshalJSON(raw []byte) error {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil || keys == nil {
		return ErrInvalid
	}
	for k, value := range keys {
		switch k {
		case "states", "fields", "flow", "node":
			if bytes.Equal(value, []byte("null")) {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	// 结构检查后按声明类型读取，避免 JSON 数值或数组隐式转换。
	type plain Profile
	return json.Unmarshal(raw, (*plain)(p))
}

// NormalizeProfile 返回独立副本。仅原目录未声明限制时沿用无状态事项。
func NormalizeProfile(p *Profile) (Profile, error) {
	if p == nil {
		return Profile{Fields: map[string][]string{}, States: []string{"STATELESS"}}, nil
	}
	if !p.validFlow() {
		return Profile{}, ErrInvalid
	}
	out := Profile{Flow: p.Flow, Node: p.Node, Fields: map[string][]string{}}
	states, ok := ordered(p.States, validIdentifier)
	if !ok {
		return Profile{}, ErrInvalid
	}
	out.States = states
	// 名称和用途精确匹配，既不合并字段也不推定额外权限。
	for key, uses := range p.Fields {
		values, ok := ordered(uses, validUse)
		if !validIdentifier(key) || !ok {
			return Profile{}, ErrInvalid
		}
		out.Fields[key] = values
	}
	return out, nil
}

// validFlow 仅批准的节点与流程动作成对生效。
func (p Profile) validFlow() bool {
	switch p.Flow {
	case "":
		return p.Node == ""
	case "submit", "withdraw", "review", "return", "approve", "confirm":
		return validIdentifier(p.Node)
	default:
		return false
	}
}

// validUse 掩码、完整读取、导出、计算和原件权限彼此独立。
func validUse(value string) bool {
	switch value {
	case "masked", "raw", "read", "write", "export", "calculate", "aggregate", "original":
		return true
	default:
		return false
	}
}

// ordered 统一排序便于库中修订与目录逐项对照，拒绝空集和重复条件。
func ordered(values []string, valid func(string) bool) ([]string, bool) {
	out := slices.Clone(values)
	slices.Sort(out)
	for i, key := range out {
		if !valid(key) || i > 0 && key == out[i-1] {
			return nil, false
		}
	}
	return out, len(out) > 0
}

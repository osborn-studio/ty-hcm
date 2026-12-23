package service

import (
	"encoding/json"
	"strings"

	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
)

// 本文件为答卷单元格 label(选项文案)读时解析(计划 152419 任务 0003):
// 按 questionType 把 RawValue 解析为选项文案,数据源 Problem.options(SINGLE/MULTIPLE)与
// Problem.config.fields(COMPOSITE),均复用题干索引已加载的完整 Problem,零额外 DB 查询。
// 全程容错:解析失败/未匹配回退原值或 name:原值,绝不 error/panic/500(label 为展示增强)。

// resolveCellLabel 答卷值→选项文案(读时解析,零额外查询)。
// 题型:payload 携带优先,缺失兜底取 Problem.question_type;仍缺则按 value 形态嗅探。
func resolveCellLabel(row answerPayloadRow, idx *answerTitleIndex) string {
	qt := row.QuestionType
	p := idx.problemOf(row.ProblemID)
	// payload 缺 questionType 时兜底取问题库题型
	if qt == "" && p != nil {
		qt = p.GetQuestionType().String()
	}
	// 题型缺失:按 value 形态嗅探(数组逗号连接,否则原文)
	if qt == "" {
		return sniffRawValue(row.RawValue)
	}
	switch qt {
	case "SINGLE":
		return resolveSingleLabel(row.RawValue, p)
	case "MULTIPLE":
		return resolveMultipleLabel(row.RawValue, p)
	case "COMPOSITE":
		return resolveCompositeLabel(row.RawValue, p)
	default:
		// TEXT/IMAGE:无选项概念
		return ""
	}
}

// problemOf 取问题库完整 Problem(条目已删时 nil)。
func (t *answerTitleIndex) problemOf(problemID uint32) *questionnaireV1.Problem {
	return t.problems[problemID]
}

// resolveSingleLabel 单选:option.value→option.label;未匹配/Problem 缺失回退原值。
func resolveSingleLabel(raw json.RawMessage, p *questionnaireV1.Problem) string {
	v, ok := decodeString(flattenRaw(raw))
	// Problem 缺失或 value 非字符串:回退原文(去引号)
	if !ok || p == nil {
		return sniffRawValue(raw)
	}
	return optionLabelOrValue(p.GetOptions(), v)
}

// resolveMultipleLabel 多选:逐值 option.label 逗号连接;部分未匹配回退该值。
func resolveMultipleLabel(raw json.RawMessage, p *questionnaireV1.Problem) string {
	vs, ok := decodeStringSlice(flattenRaw(raw))
	// Problem 缺失或 value 非数组:回退嗅探
	if !ok || p == nil {
		return sniffRawValue(raw)
	}
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		parts = append(parts, optionLabelOrValue(p.GetOptions(), v))
	}
	return strings.Join(parts, ",")
}

// resolveCompositeLabel 复合:config.fields 子题 name:值 逗号连接(select 值转 label,text 原样)。
func resolveCompositeLabel(raw json.RawMessage, p *questionnaireV1.Problem) string {
	// config 缺失/非法:回退 value 原文
	fields := parseCompositeFields(p.GetConfig())
	if len(fields) == 0 {
		return sniffRawValue(raw)
	}
	// value 非 map:回退原文
	valMap, ok := decodeStringMap(flattenRaw(raw))
	if !ok {
		return sniffRawValue(raw)
	}
	return joinCompositeLabelFields(fields, valMap)
}

// joinCompositeLabelFields 复合题子题按 fields 序产出 name:值(select 转 label,text 原样),逗号连接。
func joinCompositeLabelFields(fields []compositeField, valMap map[string]string) string {
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		v, exist := valMap[f.Key]
		if !exist {
			continue
		}
		// select 子题值转 option.label,其余原样
		if f.Type == "select" {
			v = optionLabelOrValue(f.Options, v)
		}
		parts = append(parts, f.Name+":"+v)
	}
	return strings.Join(parts, ",")
}

// compositeField 复合题子题(config.fields[] 解析结构)。
type compositeField struct {
	Key     string                           // 子题标识(= value map key)
	Name    string                           // 子题展示名(注意是 name 不是 label)
	Type    string                           // select | text | image
	Options []*questionnaireV1.ProblemOption // 仅 select 子题有
}

// parseCompositeFields 解析 config JSON 的 fields[](忽略 scoring 等平级键)。
func parseCompositeFields(configJSON string) []compositeField {
	if strings.TrimSpace(configJSON) == "" {
		return nil
	}
	var cfg struct {
		Fields []struct {
			Key     string                           `json:"key"`
			Name    string                           `json:"name"`
			Type    string                           `json:"type"`
			Options []*questionnaireV1.ProblemOption `json:"options"`
		} `json:"fields"`
	}
	// 非法 config 容错为空
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil
	}
	out := make([]compositeField, 0, len(cfg.Fields))
	for _, f := range cfg.Fields {
		out = append(out, compositeField{Key: f.Key, Name: f.Name, Type: f.Type, Options: f.Options})
	}
	return out
}

// optionLabelOrValue 在 options 内按 value 找 label;未匹配回退原 value。
func optionLabelOrValue(opts []*questionnaireV1.ProblemOption, value string) string {
	for _, o := range opts {
		if o.GetValue() == value {
			return o.GetLabel()
		}
	}
	return value
}

// flattenRaw 展平 C 端 value 的双层编码(RR-RAW):value 为 JSON 字符串原文(如 "yes"/["a"]/{...}),
// 落库 payload 时再被 JSON 编码形成双层。本函数把"字符串包 JSON"展平一层得最终 JSON 值;非双层原样返回。
func flattenRaw(raw json.RawMessage) json.RawMessage {
	var s string
	// 非 JSON 字符串(已是数组/对象/原文):原样返回
	if err := json.Unmarshal(raw, &s); err != nil {
		return raw
	}
	trimmed := strings.TrimSpace(s)
	// 内层是合法 JSON 字符串/数组/对象:展平一层
	if len(trimmed) > 0 && (trimmed[0] == '"' || trimmed[0] == '[' || trimmed[0] == '{') && json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}
	return raw
}

// decodeString 解 value 为 string。
func decodeString(raw json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

// decodeStringSlice 解 value 为 []string。
func decodeStringSlice(raw json.RawMessage) ([]string, bool) {
	var vs []string
	if err := json.Unmarshal(raw, &vs); err != nil {
		return nil, false
	}
	return vs, true
}

// decodeStringMap 解 value 为 map[string]string(COMPOSITE)。
func decodeStringMap(raw json.RawMessage) (map[string]string, bool) {
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, false
	}
	return m, true
}

// sniffRawValue 题型缺失时的兜底:复用 rawJSONToCell(数组逗号连接,字符串去引号,其余原文)。
func sniffRawValue(raw json.RawMessage) string {
	return rawJSONToCell(raw)
}

package data

import "strings"

// nillableJSON 把空/空白字符串归一为 nil,供 jsonb/json 列写入使用。
//
// 背景(RR-JSON-01):PostgreSQL 的 jsonb 列不接受空串——
// `''::jsonb` 报 22P02 "invalid input syntax for type json"。
// 客户端常把"未填写"的 JSON 字段发成 ""(见 item-drawer 的 `overrideConfig ?? ''`),
// 直接 SetNillableXxx(ptr("")) 落库 → 500。空配置的语义是"无配置",应写 NULL。
//
// 适用所有 SchemaType 为 json/jsonb + Optional + Nillable 的 string 字段
// (当前:QuestionnaireItem.override_config、Questionnaire.scoring_rules;
// 同模式未接入:Problem.config/options/reference_file_urls,联调命中时照搬)。
func nillableJSON(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

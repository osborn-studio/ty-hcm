package service

import (
	"encoding/json"
	"errors"
	"fmt"

	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
)

// scoringLevel 计分等级(Max<0 表示 +∞,内部校验用)。
type scoringLevel struct {
	Code   string
	Name   string
	Min    int64 // 区间下限(含)
	Max    int64 // 区间上限(含),<0 表示 +∞(末段)
	Color  string
	Advice string
}

// questionScore 单题计分输入(题分 + 权重)。
type questionScore struct {
	Score  int64
	Weight int64
}

// scoreableItem 可计分题目(最大选项得分 + 权重),用于 maxPossibleScore。
type scoreableItem struct {
	MaxOptionScore int64 // 该题选项最大得分
	Weight         int64 // 权重(scoring.weight,默认 1)
}

// scoringRulesConfig scoring_rules JSON 结构(PRD §4.12)。
type scoringRulesConfig struct {
	Enabled   bool           `json:"enabled"`
	Algorithm string         `json:"algorithm"`
	Levels    []rawLevel     `json:"levels"`
}
// rawLevel JSON 原始等级(maxScore 缺省/nil 表示 +∞)。
type rawLevel struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	MinScore *int64 `json:"minScore"`
	MaxScore *int64 `json:"maxScore"` // nil → +∞
	Color    string `json:"color"`
	Advice   string `json:"advice"`
}

// validateLevels 校验 levels:启用时≥2段/首段 minScore=0/升序/连续不重叠/非末段 min<max/末段覆盖+∞。
func validateLevels(levels []scoringLevel, enabled bool) error {
	// 未启用计分不校验 levels
	if !enabled {
		return nil
	}
	// 启用计分需≥2段
	if len(levels) < 2 {
		return errors.New("at least 2 levels required when scoring enabled")
	}
	// levels 段数上限 20(PRD §5.6 字段约束:2-20 段)
	if len(levels) > 20 {
		return errors.New("levels must be at most 20 segments")
	}
	// 首段下限必须为 0
	if levels[0].Min != 0 {
		return errors.New("first level minScore must be 0")
	}
	for i, lv := range levels {
		isLast := i == len(levels)-1
		// 非末段必须 min<max(零宽区间拒绝)
		if !isLast && lv.Min >= lv.Max {
			return errors.New("non-terminal level must have minScore < maxScore")
		}
		// 与前段连续不重叠:本段 min = 前段 max + 1
		if i > 0 {
			prev := levels[i-1]
			expectMin := prev.Max + 1
			if lv.Min != expectMin {
				return errors.New("levels must be contiguous and non-overlapping")
			}
		}
	}
	return nil
}

// computeTotalScore totalScore = Σ(题分 × weight),int64 计算(防 int32 溢出),仅累加计分题。
func computeTotalScore(scores []questionScore) int64 {
	var total int64
	for _, s := range scores {
		// int64 计算,防 int32 溢出
		total += s.Score * s.Weight
	}
	return total
}

// maxPossibleScore 最大可能得分 = Σ(各计分题最大选项得分 × weight),int64。
func maxPossibleScore(items []scoreableItem) int64 {
	var total int64
	for _, it := range items {
		total += it.MaxOptionScore * it.Weight
	}
	return total
}

// parseScoringRules 解析 scoring_rules JSON 为内部结构(maxScore nil → -1 表 +∞)。
// 空/非法 JSON 返回错误(调用方决定是否阻断)。
func parseScoringRules(rulesJSON string) (scoringRulesConfig, error) {
	var cfg scoringRulesConfig
	// 空 rules 视为未启用计分
	if rulesJSON == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(rulesJSON), &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// toScoringLevels 将 JSON 原始 levels 转为内部校验结构(maxScore nil → -1 表 +∞)。
func toScoringLevels(raw []rawLevel) []scoringLevel {
	out := make([]scoringLevel, 0, len(raw))
	for _, r := range raw {
		max := int64(-1) // -1 表示 +∞
		if r.MaxScore != nil {
			max = *r.MaxScore
		}
		min := int64(0)
		if r.MinScore != nil {
			min = *r.MinScore
		}
		out = append(out, scoringLevel{
			Code:   r.Code,
			Name:   r.Name,
			Min:    min,
			Max:    max,
			Color:  r.Color,
			Advice: r.Advice,
		})
	}
	return out
}

// validateScoringRules 校验问卷 scoring_rules(levels 合法性),返回是否启用计分与错误。
func validateScoringRules(rulesJSON string) error {
	cfg, err := parseScoringRules(rulesJSON)
	if err != nil {
		return errors.New("invalid scoring_rules json")
	}
	// 校验 levels(启用时)
	return validateLevels(toScoringLevels(cfg.Levels), cfg.Enabled)
}

// overrideScoringAllowKeys override_config.scoring 允许的键集(AC-22:仅 weight/multiSelectAgg)。
var overrideScoringAllowKeys = map[string]struct{}{
	"weight":         {},
	"multiSelectAgg": {},
}

// validateOverrideConfig 校验 QuestionnaireItem.override_config(AC-22)。
// 仅可覆盖 scoring.weight/multiSelectAgg;顶层或 scoring 内出现 optionScore/options 等键 → 拒绝,
// 避免绕过 Problem.options 锚点不变量(选项级 score 由 Problem 唯一承载,受 §4.14 引用态守卫保护)。
func validateOverrideConfig(overrideConfigJSON string) error {
	// 空配置放行
	if overrideConfigJSON == "" {
		return nil
	}
	// 解析为顶层 map(保留原始 JSON 片段供二级解析)
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(overrideConfigJSON), &top); err != nil {
		return errors.New("invalid override_config json")
	}
	// 顶层禁止 optionScore/options(直接覆盖选项锚点,绕过引用态守卫)
	if err := rejectOverrideAnchorKeys(top); err != nil {
		return err
	}
	// scoring 子对象键集限定 {weight, multiSelectAgg}
	return validateOverrideScoring(top["scoring"])
}

// rejectOverrideAnchorKeys 顶层出现 optionScore/options → 拒(绕过 Problem.options 锚点)。
func rejectOverrideAnchorKeys(top map[string]json.RawMessage) error {
	// optionScore 直接覆盖选项级 score
	if _, ok := top["optionScore"]; ok {
		return errors.New("override_config cannot override option scores")
	}
	// options 直接覆盖选项列表
	if _, ok := top["options"]; ok {
		return errors.New("override_config cannot override option scores")
	}
	return nil
}

// validateOverrideScoring scoring 子对象键集限定 {weight, multiSelectAgg};无 scoring 放行。
func validateOverrideScoring(scoringRaw json.RawMessage) error {
	// 无 scoring 子对象 → 放行
	if len(scoringRaw) == 0 {
		return nil
	}
	var scoring map[string]json.RawMessage
	if err := json.Unmarshal(scoringRaw, &scoring); err != nil {
		return errors.New("invalid override_config.scoring json")
	}
	// 未知键拒绝(含 optionScore/options 等,统一收口)
	for k := range scoring {
		if _, ok := overrideScoringAllowKeys[k]; !ok {
			return fmt.Errorf("override_config.scoring only allows weight/multiSelectAgg, got: %s", k)
		}
	}
	return nil
}

// problemScoringConfig Problem.config.scoring 结构(weight/multiSelectAgg)。
type problemScoringConfig struct {
	Scoring struct {
		Enabled       bool   `json:"enabled"`
		Weight        int64  `json:"weight"`
		MultiSelectAgg string `json:"multiSelectAgg"`
	} `json:"scoring"`
}

// parseProblemWeight 从 Problem.config JSON 解析计分权重(默认 1,负值/缺失→1)。
func parseProblemWeight(configJSON string) int64 {
	if configJSON == "" {
		return 1
	}
	var c problemScoringConfig
	if err := json.Unmarshal([]byte(configJSON), &c); err != nil {
		return 1
	}
	if c.Scoring.Weight <= 0 {
		return 1
	}
	return c.Scoring.Weight
}

// validateProblemScoringConfig 校验 Problem.config.scoring(AC-11 / PRD §4.11):
// 非选择题(TEXT/IMAGE/COMPOSITE)启用计分 → 拒;weight 负值 → 拒。无 config 放行。
func validateProblemScoringConfig(configJSON string, qType questionnaireV1.QuestionType) error {
	// 无 config 放行
	if configJSON == "" {
		return nil
	}
	var c problemScoringConfig
	if err := json.Unmarshal([]byte(configJSON), &c); err != nil {
		return errors.New("invalid config json")
	}
	// 非选择题启用计分 → 拒(AC-11:仅 SINGLE/MULTIPLE 可计分)
	if c.Scoring.Enabled && !isScorableType(qType) {
		return errors.New("scoring only supported for single/multi choice")
	}
	// weight 负值 → 拒(PRD §4.11:weight 须 ≥0)
	if c.Scoring.Weight < 0 {
		return errors.New("scoring weight must be >= 0")
	}
	return nil
}

// maxOptionScore 取选项中最大得分(仅 SINGLE/MULTIPLE 计分题用)。
func maxOptionScore(options []*questionnaireV1.ProblemOption) int64 {
	var max int64
	for _, opt := range options {
		if s := int64(opt.GetScore()); s > max {
			max = s
		}
	}
	return max
}

// isScorableType 题型是否可计分(仅 SINGLE/MULTIPLE,TEXT/IMAGE/COMPOSITE 贡献 0)。
func isScorableType(qType questionnaireV1.QuestionType) bool {
	return qType == questionnaireV1.QuestionType_SINGLE || qType == questionnaireV1.QuestionType_MULTIPLE
}

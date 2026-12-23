package mobile

import (
	"encoding/json"
	"math"
)

// scoringLevel 健康分级(镜像 QUE scoring_rules.levels[],MaxScore=nil 表 +∞)。
type scoringLevel struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	MinScore int64  `json:"minScore"`
	MaxScore *int64 `json:"maxScore"`
	Color    string `json:"color"`
	Advice   string `json:"advice"`
}

// scoringRules 问卷级计分规则(镜像 QUE Questionnaire.scoring_rules)。
type scoringRules struct {
	Enabled bool           `json:"enabled"`
	Levels  []scoringLevel `json:"levels"`
}

// problemScoring 题级计分配置(Problem.config.scoring 经 override_config 合并后)。
type problemScoring struct {
	Enabled        bool   `json:"enabled"`
	Weight         int64  `json:"weight"`
	MultiSelectAgg string `json:"multiSelectAgg"` // sum/max/avg,默认 sum
}

// optionScore 选项(计分锚点:value→score 映射)。
type optionScore struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Score int64  `json:"score"`
}

// scoreInput 单题计分输入(service 从快照+作答组装)。
type scoreInput struct {
	Scoring problemScoring
	Options []optionScore
	Type    string // SINGLE/MULTIPLE/TEXT/IMAGE/COMPOSITE
	Answer  string // JSON 编码作答值(SINGLE/TEXT=string, MULTIPLE=string[], COMPOSITE=map)
}

// parseProblemWeight 解析权重:≤0(含 0)/缺失→1(对齐 QUE parseProblemWeight, F14)。
func parseProblemWeight(w int64) int64 {
	// 0/负值语义=无权重配置,统一兜底为 1
	if w <= 0 {
		return 1
	}
	return w
}

// aggregateMulti 多选题按 multiSelectAgg 聚合(sum/max/avg;未知值/空值兜底 sum, F7 无 min)。
func aggregateMulti(scores []int64, agg string) int64 {
	// 空数组直接 0
	if len(scores) == 0 {
		return 0
	}
	switch agg {
	case "max":
		// 取最大
		var m int64
		for i, s := range scores {
			if i == 0 || s > m {
				m = s
			}
		}
		return m
	case "avg":
		// 整除(int64 语义,对齐 QUE PRD §4.12 int64 计算)
		var sum int64
		for _, s := range scores {
			sum += s
		}
		return sum / int64(len(scores))
	default:
		// sum(含未知值/空值兜底)
		var sum int64
		for _, s := range scores {
			sum += s
		}
		return sum
	}
}

// computeTotalScore 计算答卷总分:Σ(题分 × weight) int64。
// 仅 Scoring.Enabled=true 的题贡献;未答可选题计 0;TEXT/IMAGE/COMPOSITE 贡献 0。
func computeTotalScore(items []scoreInput) int64 {
	var total int64
	for _, it := range items {
		// 计分禁用的题跳过
		if !it.Scoring.Enabled {
			continue
		}
		// 权重兜底 + 单题分累加
		weight := parseProblemWeight(it.Scoring.Weight)
		total += questionScore(it) * weight
	}
	return total
}

// questionScore 单题分(按题型 + 作答值;未答/非计分题型=0)。
func questionScore(it scoreInput) int64 {
	// 未答可选题计 0
	if it.Answer == "" {
		return 0
	}
	// 建 value→score 表(线性扫一次,选项数小)
	scoreMap := make(map[string]int64, len(it.Options))
	for _, o := range it.Options {
		scoreMap[o.Value] = o.Score
	}
	switch it.Type {
	case "SINGLE":
		// SINGLE: answer 为 JSON string
		var v string
		if err := json.Unmarshal([]byte(it.Answer), &v); err != nil {
			return 0 // 解析失败计 0(非成员兜底)
		}
		return scoreMap[v]
	case "MULTIPLE":
		// MULTIPLE: answer 为 JSON string[]
		var vs []string
		if err := json.Unmarshal([]byte(it.Answer), &vs); err != nil {
			return 0
		}
		// 收集命中选项分再聚合
		scores := make([]int64, 0, len(vs))
		for _, v := range vs {
			scores = append(scores, scoreMap[v])
		}
		return aggregateMulti(scores, it.Scoring.MultiSelectAgg)
	default:
		// TEXT/IMAGE/COMPOSITE 不计分
		return 0
	}
}

// matchLevel 按 totalScore 匹配 levels(minScore<=total<=maxScore,末段 maxScore=nil 表 +∞)。
// levels 经 QUE validateLevels 连续从 0,合法问卷 total≥0 必命中;落空返 nil(仅异常路径)。
func matchLevel(levels []scoringLevel, total int64) *scoringLevel {
	for i := range levels {
		lv := &levels[i]
		// 上界:nil 表 +∞
		upper := int64(math.MaxInt64)
		if lv.MaxScore != nil {
			upper = *lv.MaxScore
		}
		// 区间命中(上下界均含)
		if total >= lv.MinScore && total <= upper {
			return lv
		}
	}
	return nil
}

// mapNextRoute 按 level.code 固定映射 next_route(levels 无 route 字段, F4)。
// healthy→good; at_risk/abnormal/未知→doctor(保守导向检测室); nil/空 code→good(兜底, B8)。
func mapNextRoute(level *scoringLevel) string {
	// 兜底:计分禁用/匹配落空(level=nil 或 code 空)→good
	if level == nil || level.Code == "" {
		return "good"
	}
	switch level.Code {
	case "healthy":
		return "good"
	case "at_risk", "abnormal":
		return "doctor"
	default:
		// 未知 code 保守导向检测室
		return "doctor"
	}
}

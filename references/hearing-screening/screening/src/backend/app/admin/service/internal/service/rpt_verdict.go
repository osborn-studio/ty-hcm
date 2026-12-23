package service

import (
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 本文件为筛查结论计算器(计划 805779 任务 0005,PRD §5.3 第四章节/SM-03):
// 判定阈值仅经 ReportConfigProvider 取用(RD-01 红线,禁在业务代码散落硬编码);
// ACT-08 复活时替换 Provider 实现为活动级配置,判定逻辑不改。

// RptThresholdConfig 判定阈值配置。
type RptThresholdConfig struct {
	PtaDBHL    float64 // 听阈异常阈值(任一耳 PTA 超过即异常,dB HL)
	SrsPercent float64 // 言语异常阈值(SRS 低于即异常,%)
}

// ReportConfigProvider 报告配置提供者(RD-01 抽象隔离;本期唯一实现返回系统默认)。
type ReportConfigProvider interface {
	// Thresholds 返回当前判定阈值
	Thresholds() RptThresholdConfig
}

// defaultReportConfigProvider 系统默认配置(ACT PRD TODO-A1 过渡口径:PTA=25/SRS=60)。
type defaultReportConfigProvider struct{}

// Thresholds 返回系统默认阈值(唯一硬编码点,OQ-4 医学确认后仅改此处)。
func (defaultReportConfigProvider) Thresholds() RptThresholdConfig {
	return RptThresholdConfig{PtaDBHL: 25, SrsPercent: 60}
}

// NewDefaultReportConfigProvider 构造默认配置提供者。
func NewDefaultReportConfigProvider() ReportConfigProvider {
	return defaultReportConfigProvider{}
}

// 结论四态(RC-5 verdict 枚举)。
const (
	RptVerdictAbnormal      = "ABNORMAL"       // 异常(任一类命中)
	RptVerdictNormal        = "NORMAL"         // 未见异常(三类全可判且未命中)
	RptVerdictNormalPartial = "NORMAL_PARTIAL" // 未见异常(部分项目未测)
	RptVerdictInsufficient  = "INSUFFICIENT"   // 数据不足(三类全部未测)
)

// 单类判定状态。
const (
	rptKindAbnormal = "ABNORMAL" // 该类异常
	rptKindNormal   = "NORMAL"   // 该类未见异常
	rptKindUntested = "UNTESTED" // 该类未测/数据不全
)

// RptKindFinding 单类判定结果(conclusion_json.perKind 元素)。
type RptKindFinding struct {
	Kind     string `json:"kind"`     // 类别码:pta/srs/tymp
	KindName string `json:"kindName"` // 类别名:听阈/言语/阻抗
	State    string `json:"state"`    // ABNORMAL/NORMAL/UNTESTED
	Text     string `json:"text"`     // 判定文案(含数值与阈值)
}

// RptConclusionSnapshot 结论快照(conclusion_json 结构,RC-5;阈值随快照留痕 OQ-4)。
type RptConclusionSnapshot struct {
	Verdict    string             `json:"verdict"`    // 总体结论四态
	Overall    string             `json:"overall"`    // 总体结论可读文案(D-09 起仅落列留痕,不对外展示)
	Kinds      []string           `json:"kinds"`      // 命中异常的类别码集合
	Thresholds RptThresholdConfig `json:"thresholds"` // 判定阈值快照
	PerKind    []RptKindFinding   `json:"perKind"`    // 三类逐项判定
}

// IsAbnormal 总体是否异常(报告记录 is_abnormal 列口径:未判定=nil)。
func (c *RptConclusionSnapshot) IsAbnormal() *bool {
	// 数据不足:未判定
	if c.Verdict == RptVerdictInsufficient {
		return nil
	}
	v := c.Verdict == RptVerdictAbnormal
	return &v
}

// OverallText 总体结论文案(PRD §5.3 第四章节口径)。
func (c *RptConclusionSnapshot) OverallText() string {
	switch c.Verdict {
	case RptVerdictAbnormal:
		return "异常(建议门店复核)"
	case RptVerdictNormal:
		return "未见异常"
	case RptVerdictNormalPartial:
		return "未见异常(部分项目未测)"
	default:
		return "数据不足,请人工复核"
	}
}

// rptResultIndex 结果行按条目 code 索引(判定取数用)。
type rptResultIndex map[string]*ent.TestResult

// buildRptResultIndex 构建条目 code → 结果行索引(同条目唯一,uix_dat_results_subject_item)。
func buildRptResultIndex(results []*ent.TestResult) rptResultIndex {
	idx := make(rptResultIndex, len(results))
	for _, row := range results {
		idx[row.ItemCode] = row
	}
	return idx
}

// numValue 取结果行数值(缺测/无值返回 nil)。
func (idx rptResultIndex) numValue(code string) *float64 {
	row, ok := idx[code]
	// 无行/缺测/无数值均视为未测
	if !ok || row.IsMissing || row.ValueNum == nil {
		return nil
	}
	return row.ValueNum
}

// strValue 取结果行字符串值(缺测/空串返回空)。
func (idx rptResultIndex) strValue(code string) string {
	row, ok := idx[code]
	if !ok || row.IsMissing {
		return ""
	}
	return strings.TrimSpace(row.ValueStr)
}

// ptaOf 单耳 PTA 取数(PRD §5.3:优先 PT_PTA_{side} 条目值,缺失按该耳四频现算——复用 DAT computePTA)。
func ptaOf(results []*ent.TestResult, idx rptResultIndex, side string) *float64 {
	// 优先系统计算落库的 PTA 条目
	if v := idx.numValue(ptaCodePrefix + side); v != nil {
		return v
	}
	// 兜底:四频已有值现算(四频不全返回 nil=该耳未测)
	return computePTA(results, side, 1)
}

// judgePta 听阈判定:任一耳 PTA 超过阈值→异常;双耳均无 PTA→未测。
func judgePta(results []*ent.TestResult, idx rptResultIndex, cfg RptThresholdConfig) RptKindFinding {
	f := RptKindFinding{Kind: "pta", KindName: "听阈"}
	ptaR, ptaL := ptaOf(results, idx, "R"), ptaOf(results, idx, "L")
	// 双耳均不可判→未测
	if ptaR == nil && ptaL == nil {
		f.State, f.Text = rptKindUntested, "未测(双耳 PTA 数据不全)"
		return f
	}
	// 逐耳描述与超阈判定
	parts, abnormal := make([]string, 0, 2), false
	for _, e := range []struct {
		label string
		v     *float64
	}{{"右耳", ptaR}, {"左耳", ptaL}} {
		if e.v == nil {
			parts = append(parts, e.label+"未测")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s PTA %.1f dB HL", e.label, *e.v))
		if *e.v > cfg.PtaDBHL {
			abnormal = true
		}
	}
	f.State, f.Text = rptKindNormal, strings.Join(parts, ",")+fmt.Sprintf("(阈值 %.0f dB HL),未见异常", cfg.PtaDBHL)
	if abnormal {
		f.State, f.Text = rptKindAbnormal, strings.Join(parts, ",")+fmt.Sprintf(",超过阈值 %.0f dB HL,判定异常", cfg.PtaDBHL)
	}
	return f
}

// judgeSrs 言语判定:任一耳 SRS 低于阈值→异常;双耳均无值→未测。
func judgeSrs(idx rptResultIndex, cfg RptThresholdConfig) RptKindFinding {
	f := RptKindFinding{Kind: "srs", KindName: "言语"}
	srsR, srsL := idx.numValue("SRS_R"), idx.numValue("SRS_L")
	if srsR == nil && srsL == nil {
		f.State, f.Text = rptKindUntested, "未测(双耳 SRS 无数据)"
		return f
	}
	parts, abnormal := make([]string, 0, 2), false
	for _, e := range []struct {
		label string
		v     *float64
	}{{"右耳", srsR}, {"左耳", srsL}} {
		if e.v == nil {
			parts = append(parts, e.label+"未测")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s SRS %.0f%%", e.label, *e.v))
		if *e.v < cfg.SrsPercent {
			abnormal = true
		}
	}
	f.State, f.Text = rptKindNormal, strings.Join(parts, ",")+fmt.Sprintf("(阈值 %.0f%%),未见异常", cfg.SrsPercent)
	if abnormal {
		f.State, f.Text = rptKindAbnormal, strings.Join(parts, ",")+fmt.Sprintf(",低于阈值 %.0f%%,判定异常", cfg.SrsPercent)
	}
	return f
}

// judgeTymp 阻抗判定:任一耳鼓室图类型非 A 型→异常(SM-03 规则型,As/Ad 亦属非 A);双耳均无→未测。
func judgeTymp(idx rptResultIndex) RptKindFinding {
	f := RptKindFinding{Kind: "tymp", KindName: "阻抗"}
	tr, tl := idx.strValue("IMP_TYMP_TYPE_R"), idx.strValue("IMP_TYMP_TYPE_L")
	if tr == "" && tl == "" {
		f.State, f.Text = rptKindUntested, "未测(双耳鼓室图无数据)"
		return f
	}
	parts, abnormal := make([]string, 0, 2), false
	for _, e := range []struct{ label, v string }{{"右耳", tr}, {"左耳", tl}} {
		if e.v == "" {
			parts = append(parts, e.label+"未测")
			continue
		}
		parts = append(parts, e.label+"鼓室图 "+e.v+" 型")
		// 仅标准 A 型为正常(As/Ad/B/C 均按非 A 判异常)
		if !strings.EqualFold(e.v, "A") {
			abnormal = true
		}
	}
	f.State, f.Text = rptKindNormal, strings.Join(parts, ",")+",未见异常"
	if abnormal {
		f.State, f.Text = rptKindAbnormal, strings.Join(parts, ",")+",鼓室图类型非 A 型,判定异常"
	}
	return f
}

// computeRptVerdict 三类判定汇总(纯函数,单测覆盖;阈值随快照留痕)。
func computeRptVerdict(results []*ent.TestResult, cfg RptThresholdConfig) *RptConclusionSnapshot {
	idx := buildRptResultIndex(results)
	findings := []RptKindFinding{judgePta(results, idx, cfg), judgeSrs(idx, cfg), judgeTymp(idx)}
	snap := &RptConclusionSnapshot{Thresholds: cfg, PerKind: findings, Kinds: []string{}}
	// 汇总:异常类别集合与未测计数
	untested := 0
	for _, f := range findings {
		switch f.State {
		case rptKindAbnormal:
			snap.Kinds = append(snap.Kinds, f.Kind)
		case rptKindUntested:
			untested++
		}
	}
	// 四态判定:任一异常→ABNORMAL;全未测→INSUFFICIENT;有未测→NORMAL_PARTIAL;否则 NORMAL
	switch {
	case len(snap.Kinds) > 0:
		snap.Verdict = RptVerdictAbnormal
	case untested == len(findings):
		snap.Verdict = RptVerdictInsufficient
	case untested > 0:
		snap.Verdict = RptVerdictNormalPartial
	default:
		snap.Verdict = RptVerdictNormal
	}
	// 可读总体文案随快照留痕(D-09:结论不再对外展示,文案落 conclusion_json 供 FOL/HOM 直接消费)
	snap.Overall = snap.OverallText()
	return snap
}

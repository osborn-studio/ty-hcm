// Package mobile 提供 C 端小程序的 mobile-server 服务实现。
// audiogram.go 提供听力图曲线数值提取能力(供 C 端报告 API 使用)。
// 同时提供 OAE 摘要与 WHO 1997 听力损失分级能力。
package mobile

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/devicefile"
	"go-wind-admin/app/admin/service/internal/data/ent/devicefileaction"
)

// 本文件提供听力图曲线数值提取能力(供 C 端报告 API 使用)。
// 与 rpt_xml_detail.go 的字符串表格不同,这里返回原始数值,用于前端图表渲染。

// ==================== parsed_json 反序列化结构 ====================

// xmlParsedResult 解析结果外层。
type xmlParsedResult struct {
	Typed *xmlTypedPayload `json:"typed"`
}

// xmlTypedPayload 强类型抽取结果。
type xmlTypedPayload struct {
	ToneThr     []xmlToneThrCurve `json:"toneThr"`
	DpGrams     []xmlDpGram       `json:"dpGrams"`
	TeOaeCurves []xmlTeOaeCurve   `json:"teOaeCurves"`
}

// xmlToneThrCurve 听阈曲线(侧别 × 传导方式一条)。
type xmlToneThrCurve struct {
	Side       *string           `json:"side"`
	Conduction *string           `json:"conduction"`
	Points     []xmlToneThrPoint `json:"points"`
}

// xmlToneThrPoint 听阈曲线单点(频率-阈值)。
// 掩蔽/应答状态字段与后台图表(chart-data 契约 §3.3)一致,均可能缺失。
type xmlToneThrPoint struct {
	FreqHz        *float64 `json:"freqHz"`
	ThresholdDb   *float64 `json:"thresholdDb"`
	ThresholdDbHl *float64 `json:"thresholdDbHl"`
	MaskingDb     *float64 `json:"maskingDb"`
	MaskingDbHl   *float64 `json:"maskingDbHl"`
	MaskingFreqHz *float64 `json:"maskingFreqHz"`
	ResponseStatus *string `json:"responseStatus"`
	RawStatus     *string `json:"rawStatus"`
}

// xmlDpGram DP-Gram 曲线(单耳 OAE 测量,Result 为 Pass/Fail/Refer 等)。
type xmlDpGram struct {
	Result    *string        `json:"result"`
	Timestamp *string        `json:"timestamp"`
	Points    []xmlDpGramPnt `json:"points"`
}

// xmlDpGramPnt DP-Gram 单测量点。
type xmlDpGramPnt struct {
	PointResult *string `json:"pointResult"`
}

// xmlTeOaeCurve TEOAE 曲线(频带集合)。
type xmlTeOaeCurve struct {
	Accepted *float64      `json:"accepted"`
	Rejected *float64      `json:"rejected"`
	Bands    []xmlTeOaeBnd `json:"bands"`
}

// xmlTeOaeBnd TEOAE 单频带。
type xmlTeOaeBnd struct {
	Accepted *bool `json:"accepted"`
}

// parseXmlTyped 反序列化 parsed_json 取 typed。
func parseXmlTyped(raw string) (*xmlTypedPayload, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, false
	}
	var parsed xmlParsedResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, false
	}
	return parsed.Typed, true
}

// ==================== 听力图数据提取 ====================

// AudiogramCurveData 听力图曲线数据(数值型,供前端图表渲染)。
type AudiogramCurveData struct {
	Side       string
	Conduction string
	Points     []AudiogramPointData
}

// AudiogramPointData 听力图单点数据。
// MaskingDb 为 nil 表示未掩蔽;ResponseStatus 归一化为 normal/no_response。
type AudiogramPointData struct {
	FreqHz         float64
	ThresholdDb    float64
	MaskingDb      *float64
	MaskingFreqHz  *float64
	ResponseStatus string
}

// ExtractToneThrCurves 从 parsed_json 提取原始听力图曲线(数值型)。
// 解析失败或无数据时返回空切片(不报错,遵循 RPT-R34 降级原则)。
func ExtractToneThrCurves(rawParsedJSON string) []AudiogramCurveData {
	typed, ok := parseXmlTyped(rawParsedJSON)
	if !ok || typed == nil {
		return []AudiogramCurveData{}
	}

	curves := make([]AudiogramCurveData, 0, len(typed.ToneThr))
	for _, curve := range typed.ToneThr {
		// 无测量点的曲线跳过
		if len(curve.Points) == 0 {
			continue
		}

		// 提取侧别和传导方式(空值跳过该曲线)
		side := ""
		if curve.Side != nil {
			side = *curve.Side
		}
		conduction := ""
		if curve.Conduction != nil {
			conduction = *curve.Conduction
		}
		if side == "" || conduction == "" {
			continue
		}

		// 提取测量点(过滤 nil 值;阈值/掩蔽取 HL 优先,状态归一化,与后台图表策略一致)
		points := make([]AudiogramPointData, 0, len(curve.Points))
		for _, p := range curve.Points {
			if p.FreqHz == nil {
				continue
			}
			threshold := pickFloat(p.ThresholdDbHl, p.ThresholdDb)
			if threshold == nil {
				continue
			}
			points = append(points, AudiogramPointData{
				FreqHz:         *p.FreqHz,
				ThresholdDb:    *threshold,
				MaskingDb:      pickFloat(p.MaskingDbHl, p.MaskingDb),
				MaskingFreqHz:  p.MaskingFreqHz,
				ResponseStatus: normalizeResponseStatus(p.ResponseStatus, p.RawStatus),
			})
		}

		// 无有效测量点跳过
		if len(points) == 0 {
			continue
		}

		curves = append(curves, AudiogramCurveData{
			Side:       side,
			Conduction: conduction,
			Points:     points,
		})
	}

	return curves
}

// LoadAudiogramCurvesBySubject 加载某受试者的听力图曲线(去重,最新 action_time 优先)。
// 无数据或解析失败时返回空切片(不报错)。
func LoadAudiogramCurvesBySubject(ctx context.Context, client *ent.Client, subjectID uint32) []AudiogramCurveData {
	// Step 1: 查询该受试者关联的设备文件
	files, err := client.DeviceFile.Query().
		Where(devicefile.SubjectRecordIDEQ(subjectID)).
		All(ctx)
	if err != nil {
		return []AudiogramCurveData{}
	}
	if len(files) == 0 {
		return []AudiogramCurveData{}
	}

	// Step 2: 收集文件 ID
	fileIDs := make([]uint32, 0, len(files))
	for _, f := range files {
		fileIDs = append(fileIDs, f.ID)
	}

	// Step 3: 查询听力图类别的 actions
	actions, err := client.DeviceFileAction.Query().
		Where(
			devicefileaction.DeviceFileIDIn(fileIDs...),
			devicefileaction.CategoryEQ("audiogram"),
		).
		Order(ent.Desc(devicefileaction.FieldActionTime)).
		All(ctx)
	if err != nil {
		return []AudiogramCurveData{}
	}
	if len(actions) == 0 {
		return []AudiogramCurveData{}
	}

	// Step 4: 按 (side, conduction) 去重,保留最新 action_time
	curveMap := make(map[string]AudiogramCurveData)
	for _, action := range actions {
		curves := ExtractToneThrCurves(action.ParsedJSON)
		for _, curve := range curves {
			key := curve.Side + "|" + curve.Conduction
			// 已存在则跳过(因为已按 action_time DESC 排序,第一个即最新)
			if _, exists := curveMap[key]; exists {
				continue
			}
			curveMap[key] = curve
		}
	}

	// Step 5: 转为切片返回
	result := make([]AudiogramCurveData, 0, len(curveMap))
	for _, curve := range curveMap {
		result = append(result, curve)
	}
	return result
}

// pickFloat 优先取第一个非 nil 的有限数值(掩蔽强度 0 dB 有效,不能按零值丢弃)。
func pickFloat(primary, fallback *float64) *float64 {
	if primary != nil {
		return primary
	}
	return fallback
}

// normalizeResponseStatus 归一化应答状态(与后台 chart-data 判定一致:
// responseStatus 或 rawStatus 以 noresponse 结尾均视为无应答,其余为正常)。
func normalizeResponseStatus(status, rawStatus *string) string {
	for _, s := range []*string{status, rawStatus} {
		if s == nil {
			continue
		}
		lower := strings.ToLower(strings.TrimSpace(*s))
		if lower == "no_response" ||
			lower == "audiogram_response_status_no_response" ||
			strings.HasSuffix(lower, "noresponse") {
			return "no_response"
		}
	}
	return "normal"
}

// marshalAudiogramCurvesJSON 辅助函数:将 AudiogramCurveData 切片转为 JSON(调试用)。
func marshalAudiogramCurvesJSON(curves []AudiogramCurveData) string {
	b, _ := json.Marshal(curves)
	return string(b)
}

// ==================== OAE 摘要(P1-1) ====================

// OaeSummaryData OAE 摘要数据(无侧别归因)。
type OaeSummaryData struct {
	DpGramPassCount    int32
	DpGramFailCount    int32
	TeOaeAcceptedCount int32
	TeOaeRejectedCount int32
	HasData            bool
}

// extractOaeSummaryFromAction 从单个 OAE 类别 action 提取 OAE 摘要片段。
// Result 判定遵循宽松规则:"Pass"/"Pass refer"/"REFER"(大写不敏感)
// 中仅 "Pass" 视为通过;其它非空结果视为未通过。
func extractOaeSummaryFromAction(rawParsedJSON string) OaeSummaryData {
	typed, ok := parseXmlTyped(rawParsedJSON)
	if !ok || typed == nil {
		return OaeSummaryData{}
	}
	var s OaeSummaryData

	// DP-Gram 总体结果计数
	for _, gram := range typed.DpGrams {
		if gram.Result == nil {
			continue
		}
		s.HasData = true
		if strings.EqualFold(strings.TrimSpace(*gram.Result), "pass") {
			s.DpGramPassCount++
		} else {
			s.DpGramFailCount++
		}
	}

	// TEOAE 接受/拒绝频带计数(优先使用 bands 逐条统计;若 bands 缺失则回退到曲线级 accepted/rejected 字段)
	for _, curve := range typed.TeOaeCurves {
		if len(curve.Bands) > 0 {
			for _, b := range curve.Bands {
				if b.Accepted == nil {
					continue
				}
				s.HasData = true
				if *b.Accepted {
					s.TeOaeAcceptedCount++
				} else {
					s.TeOaeRejectedCount++
				}
			}
			continue
		}
		// 回退:曲线级 accepted/rejected 字段
		if curve.Accepted != nil || curve.Rejected != nil {
			s.HasData = true
			if curve.Accepted != nil && *curve.Accepted > 0 {
				s.TeOaeAcceptedCount += int32(*curve.Accepted)
			}
			if curve.Rejected != nil && *curve.Rejected > 0 {
				s.TeOaeRejectedCount += int32(*curve.Rejected)
			}
		}
	}

	return s
}

// LoadOaeSummaryBySubject 加载某受试者的 OAE 摘要(汇总所有 OAE 类别 actions)。
// 无数据或解析失败时返回 HasData=false。
func LoadOaeSummaryBySubject(ctx context.Context, client *ent.Client, subjectID uint32) OaeSummaryData {
	files, err := client.DeviceFile.Query().
		Where(devicefile.SubjectRecordIDEQ(subjectID)).
		All(ctx)
	if err != nil || len(files) == 0 {
		return OaeSummaryData{}
	}

	fileIDs := make([]uint32, 0, len(files))
	for _, f := range files {
		fileIDs = append(fileIDs, f.ID)
	}

	actions, err := client.DeviceFileAction.Query().
		Where(
			devicefileaction.DeviceFileIDIn(fileIDs...),
			devicefileaction.CategoryEQ("oae"),
		).
		Order(ent.Desc(devicefileaction.FieldActionTime)).
		All(ctx)
	if err != nil || len(actions) == 0 {
		return OaeSummaryData{}
	}

	// 取最新一次 OAE 测量作为摘要(避免多次测量累加混淆)。
	// 同一受试者通常只有 1~2 次 OAE 测量;取第一个 action 即可(已按 DESC 排序)。
	// 为兼容单次 action 内包含多 DpGram 的情况,解析整个 action 的 typed。
	// 如后续需要"最新按侧别分组",可在此处扩展。
	summary := extractOaeSummaryFromAction(actions[0].ParsedJSON)
	return summary
}

// ==================== WHO 1997 听力损失分级(P1-2) ====================

// HearingLossGradeData 听力损失分级数据。
type HearingLossGradeData struct {
	LeftPtaDb        float64
	RightPtaDb       float64
	LeftWhoGrade     int32
	RightWhoGrade    int32
	LeftGradeName    string
	RightGradeName   string
	OverallWhoGrade  int32
	OverallGradeName string
	HasData          bool
}

// whoGradeName WHO 1997 等级中文描述。
// grade 取值:0 正常,1 轻度,2 中度,3 中重度,4 重度,5 极重度。
func whoGradeName(grade int32) string {
	switch grade {
	case 0:
		return "正常"
	case 1:
		return "轻度听力下降"
	case 2:
		return "中度听力下降"
	case 3:
		return "中重度听力下降"
	case 4:
		return "重度听力下降"
	case 5:
		return "极重度听力下降"
	default:
		return ""
	}
}

// whoGradeFromPta 根据 WHO 1997 标准将 PTA(dB HL)映射为等级编码。
// ≤25 正常(0),26-40 轻度(1),41-55 中度(2),56-70 中重度(3),71-90 重度(4),>90 极重度(5)。
func whoGradeFromPta(ptaDb float64) int32 {
	switch {
	case ptaDb <= 25:
		return 0
	case ptaDb <= 40:
		return 1
	case ptaDb <= 55:
		return 2
	case ptaDb <= 70:
		return 3
	case ptaDb <= 90:
		return 4
	default:
		return 5
	}
}

// computePTA 计算 500/1000/2000/4000Hz 四频均值(标准 PTA)。
// 若有效点 <4 个,返回 NaN(表示不可用)。
func computePTA(curve *AudiogramCurveData) float64 {
	if curve == nil || len(curve.Points) == 0 {
		return math.NaN()
	}
	targetFreqs := map[float64]struct{}{500: {}, 1000: {}, 2000: {}, 4000: {}}
	sum := 0.0
	count := 0
	for _, p := range curve.Points {
		if _, ok := targetFreqs[p.FreqHz]; ok {
			sum += p.ThresholdDb
			count++
		}
	}
	if count < 4 {
		return math.NaN()
	}
	return sum / 4.0
}

// findAirCurve 在曲线列表中查找指定侧别的气导曲线(优先 air;不存在则返回 nil)。
func findAirCurve(curves []AudiogramCurveData, side string) *AudiogramCurveData {
	for i := range curves {
		if curves[i].Side == side && curves[i].Conduction == "air" {
			return &curves[i]
		}
	}
	return nil
}

// ComputeHearingLossGrade 基于听力图曲线计算 WHO 1997 听力损失分级。
// 综合等级取较好耳(PTA 较低者)。无数据时返回 HasData=false。
func ComputeHearingLossGrade(curves []AudiogramCurveData) HearingLossGradeData {
	d := HearingLossGradeData{}
	if len(curves) == 0 {
		return d
	}

	leftCurve := findAirCurve(curves, "left")
	rightCurve := findAirCurve(curves, "right")

	leftPta := computePTA(leftCurve)
	rightPta := computePTA(rightCurve)

	leftOk := !math.IsNaN(leftPta)
	rightOk := !math.IsNaN(rightPta)
	if !leftOk && !rightOk {
		return d
	}
	d.HasData = true

	if leftOk {
		d.LeftPtaDb = math.Round(leftPta*10) / 10
		d.LeftWhoGrade = whoGradeFromPta(leftPta)
		d.LeftGradeName = whoGradeName(d.LeftWhoGrade)
	}
	if rightOk {
		d.RightPtaDb = math.Round(rightPta*10) / 10
		d.RightWhoGrade = whoGradeFromPta(rightPta)
		d.RightGradeName = whoGradeName(d.RightWhoGrade)
	}

	// 综合等级:取较好耳(PTA 较低);仅单耳有效时以该耳为准
	switch {
	case leftOk && rightOk:
		if leftPta <= rightPta {
			d.OverallWhoGrade = d.LeftWhoGrade
		} else {
			d.OverallWhoGrade = d.RightWhoGrade
		}
	case leftOk:
		d.OverallWhoGrade = d.LeftWhoGrade
	default:
		d.OverallWhoGrade = d.RightWhoGrade
	}
	d.OverallGradeName = whoGradeName(d.OverallWhoGrade)

	return d
}

// ==================== 辅助 ====================

// sortCurvesForDeterminism 按 (side, conduction) 排序使输出稳定(供测试/调试)。
func sortCurvesForDeterminism(curves []AudiogramCurveData) {
	sort.Slice(curves, func(i, j int) bool {
		if curves[i].Side != curves[j].Side {
			return curves[i].Side < curves[j].Side
		}
		return curves[i].Conduction < curves[j].Conduction
	})
}

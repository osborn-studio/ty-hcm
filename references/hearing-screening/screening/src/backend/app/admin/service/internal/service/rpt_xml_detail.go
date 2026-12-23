package service

import (
	"encoding/json"
	"strconv"
	"strings"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 本文件为 XML 解析明细归一化器(计划 526096 任务 0003,PRD §5.3 第三章节/RPT-R34):
// 把 dev_device_file_actions.parsed_json 的 typed 强类型结构归一为「与设备格式解耦的表格模型」,
// 由汇总接口与 PDF 渲染两个出口共用(RPT-R33)；耳镜图文由共享耳镜装配器独立处理。

// 兜底文案(RPT-R34:解析异常不报错,退化为元信息 + 说明)
const (
	xmlNoteNoTyped    = "该测量无结构化明细，详见 XML 报告检索" // 无强类型明细/类别不支持
	xmlNoteUnreadable = "解析结果不可读，详见 XML 报告检索"   // parsed_json 缺失或反序列化失败
	xmlCellDash       = "-"                     // 空值展示占位
)

// xmlCategoryNames 测量类别中文名(与前端 enum.deviceFile.category 逐字一致)。
var xmlCategoryNames = map[string]string{
	"audiogram":      "听力图",
	"impedance":      "声导抗",
	"oae":            "耳声发射",
	"rem":            "真耳分析",
	"hit":            "助听器测试",
	"video_otoscopy": "视频耳镜",
	"speech_mapping": "言语测听",
	"other_info":     "其他信息",
	"unknown":        "未知类别",
}

// xmlSideNames 侧别中文名(与前端 enum.deviceFile.side 一致)。
var xmlSideNames = map[string]string{"right": "右耳", "left": "左耳"}

// xmlConductionNames 传导方式中文名(与前端 enum.deviceFile.conduction 一致)。
var xmlConductionNames = map[string]string{"air": "气导", "bone": "骨导", "soundfield": "声场"}

// ==================== parsed_json 反序列化结构(仅 typed,generic 不解析) ====================

// xmlParsedResult 解析结果外层(generic 原文不落结构体,避免无谓内存与误入报告)。
type xmlParsedResult struct {
	Typed *xmlTypedPayload `json:"typed"`
}

// xmlTypedPayload 强类型抽取结果(听阈/鼓室图/OAE;数值字段可为 null,用指针区分缺失)。
type xmlTypedPayload struct {
	ToneThr         []xmlToneThrCurve `json:"toneThr"`
	Tympanograms    []xmlTympanogram  `json:"tympanograms"`
	DpGrams         []xmlDpGram       `json:"dpGrams"`
	TeOaeCurves     []xmlTeOaeCurve   `json:"teOaeCurves"`
	ReflexTestCount *int              `json:"reflexTestCount"`
	EtfpTestCount   *int              `json:"etfpTestCount"`
}

// xmlToneThrCurve 听阈曲线(侧别 × 传导方式一条)。
type xmlToneThrCurve struct {
	Side              *string           `json:"side"`
	Conduction        *string           `json:"conduction"`
	Output            *string           `json:"output"`
	Transducer        *string           `json:"transducer"`
	MaskingOutput     *string           `json:"maskingOutput"`
	MaskingTransducer *string           `json:"maskingTransducer"`
	Points            []xmlToneThrPoint `json:"points"`
}

// xmlToneThrPoint 听阈曲线单点(频率、阈值、可选掩蔽与应答状态)。
type xmlToneThrPoint struct {
	FreqHz         *float64 `json:"freqHz"`
	ThresholdDb    *float64 `json:"thresholdDb"`
	MaskingFreqHz  *float64 `json:"maskingFreqHz"`
	MaskingDb      *float64 `json:"maskingDb"`
	ResponseStatus *string  `json:"responseStatus"`
	RawStatus      *string  `json:"rawStatus"`
}

// xmlTympanogram 鼓室图参数(9 项,缺项为 null)。
type xmlTympanogram struct {
	TympType             *string  `json:"tympType"`
	TwDaPa               *float64 `json:"twDaPa"`
	StaticAdmittanceMmho *float64 `json:"staticAdmittanceMmho"`
	TppDaPa              *float64 `json:"tppDaPa"`
	EcvMl                *float64 `json:"ecvMl"`
	ProbeToneFrequencyHz *float64 `json:"probeToneFrequencyHz"`
	PressureDaPa         *float64 `json:"pressureDaPa"`
	Device               *string  `json:"device"`
	SerialNo             *string  `json:"serialNo"`
}

// xmlDpGram DP-Gram 曲线。
type xmlDpGram struct {
	Result    *string        `json:"result"`
	Timestamp *string        `json:"timestamp"`
	Points    []xmlDpGramPnt `json:"points"`
}

// xmlDpGramPnt DP-Gram 单测量点。
type xmlDpGramPnt struct {
	F1Hz        *float64 `json:"f1Hz"`
	F2Hz        *float64 `json:"f2Hz"`
	Dp1LevelDb  *float64 `json:"dp1LevelDb"`
	Dp1NoiseDb  *float64 `json:"dp1NoiseDb"`
	PointResult *string  `json:"pointResult"`
}

// xmlTeOaeCurve TEOAE 曲线(频带集合)。
type xmlTeOaeCurve struct {
	Accepted *float64      `json:"accepted"`
	Rejected *float64      `json:"rejected"`
	Bands    []xmlTeOaeBnd `json:"bands"`
}

// xmlTeOaeBnd TEOAE 单频带。
type xmlTeOaeBnd struct {
	FrequencyHz        *float64 `json:"frequencyHz"`
	EmissionStrengthDb *float64 `json:"emissionStrengthDb"`
	SnRatioDb          *float64 `json:"snRatioDb"`
	Accepted           *bool    `json:"accepted"`
}

// ==================== 归一化入口 ====================

// buildXmlActionDetail 单个测量 Action 归一化为明细(绝不返回错误:异常一律退化为元信息 + 兜底文案)。
func buildXmlActionDetail(action *ent.DeviceFileAction) ReportXmlAction {
	detail := ReportXmlAction{
		CategoryName: xmlCategoryName(action.Category),
		DataType:     dashIfEmpty(action.DataType),
		ActionTime:   dashIfEmpty(action.ActionTime),
	}
	typed, ok := parseXmlTyped(action.ParsedJSON)
	// 解析不可读:仅保留元信息
	if !ok {
		detail.Note = xmlNoteUnreadable
		return detail
	}
	detail.Tables, detail.Note = buildXmlTables(action.Category, typed)
	detail.Audiogram = buildAudiogramFromAction(action)
	return detail
}

// parseXmlTyped 反序列化 parsed_json 取 typed(空串/非法 JSON 返回 ok=false)。
func parseXmlTyped(raw string) (*xmlTypedPayload, bool) {
	// 空解析结果视为不可读
	if strings.TrimSpace(raw) == "" {
		return nil, false
	}
	var parsed xmlParsedResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, false
	}
	return parsed.Typed, true
}

// buildXmlTables 按类别分派归一化(无强类型产出时回兜底文案)。
func buildXmlTables(category string, typed *xmlTypedPayload) ([]ReportXmlTable, string) {
	// typed 缺失(仅通用结构化)直接兜底
	if typed == nil {
		return nil, xmlNoteNoTyped
	}
	var tables []ReportXmlTable
	var note string
	switch category {
	case "audiogram":
		tables = buildToneThrTables(typed.ToneThr)
	case "impedance":
		tables, note = buildTympanogramTable(typed)
	case "oae":
		tables = buildOaeTables(typed)
	}
	// 该类别无强类型数据:兜底文案(note 让位)
	if len(tables) == 0 {
		return nil, xmlNoteNoTyped
	}
	return tables, note
}

// ==================== 听力图(audiogram) ====================

// buildToneThrTables 听阈曲线逐条成表(标题含侧别/传导方式,附换能器与输出)。
func buildToneThrTables(curves []xmlToneThrCurve) []ReportXmlTable {
	tables := make([]ReportXmlTable, 0, len(curves))
	for _, curve := range curves {
		// 无测量点的曲线不出表
		if len(curve.Points) == 0 {
			continue
		}
		table := ReportXmlTable{
			Title: toneThrTitle(curve),
			Headers: []string{
				"频率(Hz)", "阈值(dB HL)", "掩蔽频率(Hz)", "掩蔽(dB HL)", "应答",
			},
		}
		for _, point := range curve.Points {
			table.Rows = append(table.Rows, toneThrRow(point))
		}
		tables = append(tables, table)
	}
	return tables
}

// toneThrRow 把纯音点格式化为兼容表格行。
func toneThrRow(point xmlToneThrPoint) []string {
	return []string{
		numCell(point.FreqHz),
		numCell(point.ThresholdDb),
		numCell(point.MaskingFreqHz),
		numCell(point.MaskingDb),
		toneResponseCell(point),
	}
}

// toneResponseCell 把点级应答状态格式化为中文。
func toneResponseCell(point xmlToneThrPoint) string {
	if audiogramResponseStatus(stringValue(point.ResponseStatus), stringValue(point.RawStatus)) ==
		screeningV1.AudiogramResponseStatus_AUDIOGRAM_RESPONSE_STATUS_NO_RESPONSE {
		return "无应答"
	}
	return "正常"
}

// toneThrTitle 听阈曲线表标题:"{侧别} · {传导方式}"(换能器/输出非空时追加)。
func toneThrTitle(curve xmlToneThrCurve) string {
	title := enumName(xmlSideNames, curve.Side) + " · " + enumName(xmlConductionNames, curve.Conduction)
	var extras []string
	// 换能器与输出为可选补充信息
	if v := strCell(curve.Transducer); v != xmlCellDash {
		extras = append(extras, "换能器 "+v)
	}
	if v := strCell(curve.Output); v != xmlCellDash {
		extras = append(extras, "输出 "+v)
	}
	if len(extras) == 0 {
		return title
	}
	return title + "（" + strings.Join(extras, "｜") + "）"
}

// ==================== 声导抗(impedance) ====================

// tympColumn 鼓室图参数列定义(表头 + 取值器,列过滤与前端 tympColumns 口径一致)。
type tympColumn struct {
	header string
	value  func(xmlTympanogram) *string
}

// tympColumns 鼓室图九参数列(顺序固定,与前端一致)。
var tympColumns = []tympColumn{
	{"鼓室图类型", func(t xmlTympanogram) *string { return t.TympType }},
	{"TW(daPa)", func(t xmlTympanogram) *string { return numPtr(t.TwDaPa) }},
	{"静态声导纳(mmho)", func(t xmlTympanogram) *string { return numPtr(t.StaticAdmittanceMmho) }},
	{"TPP(daPa)", func(t xmlTympanogram) *string { return numPtr(t.TppDaPa) }},
	{"外耳道容积(ml)", func(t xmlTympanogram) *string { return numPtr(t.EcvMl) }},
	{"探测音频率(Hz)", func(t xmlTympanogram) *string { return numPtr(t.ProbeToneFrequencyHz) }},
	{"压力(daPa)", func(t xmlTympanogram) *string { return numPtr(t.PressureDaPa) }},
	{"设备", func(t xmlTympanogram) *string { return t.Device }},
	{"序列号", func(t xmlTympanogram) *string { return t.SerialNo }},
}

// buildTympanogramTable 鼓室图参数表(仅保留至少一行有值的列)+ 反射/ETFP 计数备注。
func buildTympanogramTable(typed *xmlTypedPayload) ([]ReportXmlTable, string) {
	// 无鼓室图数据
	if len(typed.Tympanograms) == 0 {
		return nil, ""
	}
	cols := pickTympColumns(typed.Tympanograms)
	// 全部参数皆空:不出表
	if len(cols) == 0 {
		return nil, ""
	}
	table := ReportXmlTable{Title: "鼓室图参数"}
	for _, col := range cols {
		table.Headers = append(table.Headers, col.header)
	}
	// 每个鼓室图一行
	for _, item := range typed.Tympanograms {
		row := make([]string, 0, len(cols))
		for _, col := range cols {
			row = append(row, strCell(col.value(item)))
		}
		table.Rows = append(table.Rows, row)
	}
	return []ReportXmlTable{table}, tympCountNote(typed)
}

// pickTympColumns 过滤出至少有一行非空的参数列。
func pickTympColumns(items []xmlTympanogram) []tympColumn {
	cols := make([]tympColumn, 0, len(tympColumns))
	for _, col := range tympColumns {
		for _, item := range items {
			if col.value(item) != nil {
				cols = append(cols, col)
				break
			}
		}
	}
	return cols
}

// tympCountNote 反射/ETFP 测试次数备注(两者皆空时无备注)。
func tympCountNote(typed *xmlTypedPayload) string {
	if typed.ReflexTestCount == nil && typed.EtfpTestCount == nil {
		return ""
	}
	return "声反射测试次数 " + intCell(typed.ReflexTestCount) + "｜咽鼓管功能测试次数 " + intCell(typed.EtfpTestCount)
}

// ==================== 耳声发射(oae) ====================

// buildOaeTables DP-Gram 与 TEOAE 逐条成表。
func buildOaeTables(typed *xmlTypedPayload) []ReportXmlTable {
	tables := make([]ReportXmlTable, 0, len(typed.DpGrams)+len(typed.TeOaeCurves))
	tables = append(tables, buildDpGramTables(typed.DpGrams)...)
	tables = append(tables, buildTeOaeTables(typed.TeOaeCurves)...)
	return tables
}

// buildDpGramTables DP-Gram 点表(结果与时间进标题)。
func buildDpGramTables(grams []xmlDpGram) []ReportXmlTable {
	tables := make([]ReportXmlTable, 0, len(grams))
	for _, gram := range grams {
		// 无测量点不出表
		if len(gram.Points) == 0 {
			continue
		}
		table := ReportXmlTable{
			Title:   "DP-Gram（结果 " + strCell(gram.Result) + "｜时间 " + strCell(gram.Timestamp) + "）",
			Headers: []string{"F1(Hz)", "F2(Hz)", "DP(dB)", "噪声(dB)", "点结果"},
		}
		for _, p := range gram.Points {
			table.Rows = append(table.Rows, []string{
				numCell(p.F1Hz), numCell(p.F2Hz), numCell(p.Dp1LevelDb), numCell(p.Dp1NoiseDb), strCell(p.PointResult),
			})
		}
		tables = append(tables, table)
	}
	return tables
}

// buildTeOaeTables TEOAE 频带表(接受/拒绝计数进标题)。
func buildTeOaeTables(curves []xmlTeOaeCurve) []ReportXmlTable {
	tables := make([]ReportXmlTable, 0, len(curves))
	for _, curve := range curves {
		// 无频带不出表
		if len(curve.Bands) == 0 {
			continue
		}
		table := ReportXmlTable{
			Title:   "TEOAE 频带（接受 " + numCell(curve.Accepted) + "｜拒绝 " + numCell(curve.Rejected) + "）",
			Headers: []string{"频率(Hz)", "发射强度(dB)", "信噪比(dB)", "是否接受"},
		}
		for _, band := range curve.Bands {
			table.Rows = append(table.Rows, []string{
				numCell(band.FrequencyHz), numCell(band.EmissionStrengthDb), numCell(band.SnRatioDb), boolCell(band.Accepted),
			})
		}
		tables = append(tables, table)
	}
	return tables
}

// ==================== 单元格格式化助手 ====================

// xmlCategoryName 类别中文名(未知 key 直出原值,空值置"未知类别")。
func xmlCategoryName(category string) string {
	if name, ok := xmlCategoryNames[category]; ok {
		return name
	}
	return dashIfEmpty(category)
}

// enumName 枚举中文名(未知/空值直出原值或占位)。
func enumName(names map[string]string, value *string) string {
	if value == nil {
		return xmlCellDash
	}
	if name, ok := names[*value]; ok {
		return name
	}
	return dashIfEmpty(*value)
}

// numCell 数值单元格(去尾零;nil 置占位)。
func numCell(v *float64) string {
	if v == nil {
		return xmlCellDash
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// numPtr 数值转字符串指针(nil 透传,供列过滤判空)。
func numPtr(v *float64) *string {
	if v == nil {
		return nil
	}
	s := strconv.FormatFloat(*v, 'f', -1, 64)
	return &s
}

// intCell 整数单元格(nil 置占位)。
func intCell(v *int) string {
	if v == nil {
		return xmlCellDash
	}
	return strconv.Itoa(*v)
}

// strCell 字符串单元格(nil/空串置占位)。
func strCell(v *string) string {
	if v == nil {
		return xmlCellDash
	}
	return dashIfEmptyWith(*v, xmlCellDash)
}

// boolCell 布尔单元格(nil 置占位)。
func boolCell(v *bool) string {
	if v == nil {
		return xmlCellDash
	}
	if *v {
		return "是"
	}
	return "否"
}

// dashIfEmptyWith 空串置指定占位符(与 dashIfEmpty 的"—"口径区分:明细表内统一用"-")。
func dashIfEmptyWith(s, placeholder string) string {
	if strings.TrimSpace(s) == "" {
		return placeholder
	}
	return s
}

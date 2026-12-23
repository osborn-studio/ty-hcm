package otoxml

import (
	"encoding/xml"
	"strings"
)

func init() {
	extractors = append(extractors, &audiogramExtractor{})
}

// audiogramExtractor 抽取 aud200_x 纯音 THR 听力图（PRD 字段基线：左右耳×频点阈值）。
// 言语计分（SRS）结构复杂且映射口径未定，本期由通用 JSON 覆盖。
type audiogramExtractor struct{}

// Match 命名空间含 aud200 且根元素为 TAudioSession
func (e *audiogramExtractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "aud200") && rootName == "TAudioSession"
}

// xmlToneAudiogram 命名空间无关映射（local-name 匹配，兼容真机混版命名空间）。
type xmlToneAudiogram struct {
	Curves []xmlToneCurve `xml:"ToneTHRAudiogram>TToneTHRAudiogram"` // 听阈曲线
}

// xmlToneCurve 描述单条纯音听阈曲线。
type xmlToneCurve struct {
	MeasCond xmlToneMeasCond `xml:"MeasCond"`         // 测量条件
	Points   []xmlTonePoint  `xml:"Curve>TTonePoint"` // 频点
}

// xmlToneMeasCond 描述主测量通道和可选掩蔽通道。
type xmlToneMeasCond struct {
	SignalOutput1 string `xml:"SignalOutput1,attr"` // 主输出
	SignalOutput2 string `xml:"SignalOutput2,attr"` // 掩蔽输出
	TransType1    string `xml:"TransType1,attr"`    // 主换能器
	TransType2    string `xml:"TransType2,attr"`    // 掩蔽换能器
}

// xmlTonePoint 描述主听阈、可选掩蔽强度和应答状态。
type xmlTonePoint struct {
	Freq1            int    `xml:"Freq1,attr"`            // 主频率
	Intensity1       *int   `xml:"Intensity1,attr"`       // 主强度，指针用于区分缺失与 0
	Freq2            *int   `xml:"Freq2,attr"`            // 掩蔽频率
	Intensity2       *int   `xml:"Intensity2,attr"`       // 掩蔽通道强度，指针用于保留 0
	MaskingThreshold *int   `xml:"MaskingThreshold,attr"` // 扩展协议掩蔽阈值
	Status           string `xml:"Status,attr"`           // 设备应答状态
}

const undefinedInt = -32767 // xml_trans.md 约定的未定义值

// Extract 抽取纯音 THR 曲线：dB10 换算、未定义点丢弃、侧别/传导判定
func (e *audiogramExtractor) Extract(a Action) (map[string]any, error) {
	var raw xmlToneAudiogram
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	curves := make([]map[string]any, 0, len(raw.Curves))
	for _, c := range raw.Curves {
		// 每条曲线独立换算，保留主测量与掩蔽通道语义。
		curves = append(curves, buildToneCurve(c))
	}
	return map[string]any{"toneThr": curves}, nil
}

// buildToneCurve 组装单条强类型纯音曲线。
func buildToneCurve(curve xmlToneCurve) map[string]any {
	condition := curve.MeasCond
	result := map[string]any{
		"side":       sideOf(condition.SignalOutput1),
		"conduction": conductionOf(condition.SignalOutput1),
		"output":     condition.SignalOutput1,
		"transducer": condition.TransType1,
		"points":     buildTonePoints(curve.Points),
	}
	// 掩蔽通道是可选元数据，缺失时保持历史 JSON 形状。
	if condition.SignalOutput2 != "" {
		result["maskingOutput"] = condition.SignalOutput2
	}
	if condition.TransType2 != "" {
		result["maskingTransducer"] = condition.TransType2
	}
	return result
}

// buildTonePoints 换算有效频点并丢弃未定义主阈值。
func buildTonePoints(raw []xmlTonePoint) []map[string]any {
	points := make([]map[string]any, 0, len(raw))
	for _, point := range raw {
		// 主频率或主强度无效时，该点不能进入听阈模型。
		if point.Freq1 <= 0 || point.Intensity1 == nil || *point.Intensity1 == undefinedInt {
			continue
		}
		points = append(points, buildTonePoint(point))
	}
	return points
}

// buildTonePoint 组装单个纯音频点并保留可选掩蔽零值。
func buildTonePoint(raw xmlTonePoint) map[string]any {
	status, original := normalizeResponseStatus(raw.Status)
	point := map[string]any{
		"freqHz":         raw.Freq1,
		"thresholdDb":    float64(*raw.Intensity1) / 10.0,
		"responseStatus": status,
	}
	// 原始尾值便于兼容未知设备枚举和排障。
	if original != "" {
		point["rawStatus"] = original
	}
	addToneMasking(point, raw)
	return point
}

// addToneMasking 把有效掩蔽强度和频率加入频点。
func addToneMasking(point map[string]any, raw xmlTonePoint) {
	// 缺失或哨兵值表示该点没有可展示的掩蔽强度。
	intensity := toneMaskingIntensity(raw)
	if intensity == nil {
		return
	}
	point["maskingDb"] = float64(*intensity) / 10.0
	// Freq2 有效时保留设备给出的掩蔽频率，否则展示层回退主频率。
	if raw.Freq2 != nil && *raw.Freq2 > 0 {
		point["maskingFreqHz"] = *raw.Freq2
	}
}

// toneMaskingIntensity 优先读取标准掩蔽通道，缺失时兼容扩展掩蔽阈值。
func toneMaskingIntensity(raw xmlTonePoint) *int {
	if validToneIntensity(raw.Intensity2) {
		return raw.Intensity2
	}
	if validToneIntensity(raw.MaskingThreshold) {
		return raw.MaskingThreshold
	}
	return nil
}

// validToneIntensity 判断强度字段存在且不是协议未定义哨兵值。
func validToneIntensity(value *int) bool {
	return value != nil && *value != undefinedInt
}

// normalizeResponseStatus 归一设备枚举；只有 NoResponse 属于无应答。
func normalizeResponseStatus(status string) (normalized, original string) {
	original = strings.TrimSpace(stripEnumPrefix(status))
	// 缺失、NoStatus、AlwaysResponse 和未知值都按兼容正常点绘制。
	if strings.EqualFold(original, "NoResponse") {
		return "no_response", original
	}
	return "normal", original
}

// stripEnumPrefix 去除 4.92 枚举类型前缀（G-7：so_IPR→IPR、st_Tone→Tone；4.80 裸值原样返回）
func stripEnumPrefix(v string) string {
	if i := strings.LastIndex(v, "_"); i >= 0 {
		return v[i+1:]
	}
	return v
}

// sideOf 去前缀后按末位 R/L 定侧别（AcR/so_IPR/so_BCR → right；AcL/so_IPL → left）
func sideOf(signalOutput string) string {
	s := strings.ToUpper(stripEnumPrefix(signalOutput))
	switch {
	case strings.HasSuffix(s, "R"):
		return "right"
	case strings.HasSuffix(s, "L"):
		return "left"
	default:
		return ""
	}
}

// conductionOf 去前缀后按输出类型族定传导方式（PRD §5.10.3 T-1）：
// AC*/IP*/INS* → air（压耳式/插入式气导）；BC* → bone（骨导）；SF*/FF* → soundfield（声场）
func conductionOf(signalOutput string) string {
	s := strings.ToUpper(stripEnumPrefix(signalOutput))
	switch {
	case strings.HasPrefix(s, "AC"), strings.HasPrefix(s, "IP"), strings.HasPrefix(s, "INS"):
		return "air"
	case strings.HasPrefix(s, "BC"):
		return "bone"
	case strings.HasPrefix(s, "SF"), strings.HasPrefix(s, "FF"):
		return "soundfield"
	default:
		return ""
	}
}

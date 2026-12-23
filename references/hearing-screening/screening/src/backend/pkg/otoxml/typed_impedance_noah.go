package otoxml

import (
	"encoding/xml"
	"strings"
)

func init() {
	extractors = append(extractors, &impedanceNoahExtractor{})
}

// noahAdmittanceRoot NOAH 导抗会话根元素局部名（该根元素声明 xmlns=""，命名空间下沉到子元素）
const noahAdmittanceRoot = "TAdmittanceSessionNoah"

// impedanceNoahExtractor 抽取 HIMSA NOAH 导抗格式（TAdmittanceSessionNoah，
// 命名空间 http://www.himsa.com/Measurement/Admittance/501）。
// 真机 OTOsuite 4.92 + Zodiac 导出的即此格式：与 xml_trans.md §7 的 impedance100_3（属性式）
// 结构不同，鼓室图参数以元素承载；侧别不在 Public XML 内，只存在于 ActionId@DataType。
// 输出键与 impedance100_x 抽取器归一（CT-03），使 TST 同一套 TYPED 映射跨格式取数一致。
type impedanceNoahExtractor struct{}

// Match 命名空间含 admittance；根元素兜底（防子元素命名空间缺失时整树无命名空间）
func (e *impedanceNoahExtractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "admittance") || rootName == noahAdmittanceRoot
}

// xmlImpNoah 命名空间无关映射（local-name 匹配，兼容根元素空命名空间与子元素 HIMSA 命名空间混版）
type xmlImpNoah struct {
	Tymps    []xmlNoahTympTest `xml:"TympanogramTest>TympanogramTest_Type"` // 鼓室图测试
	Reflexes []struct{}        `xml:"ReflexTest>ReflexTest_Type"`           // 声反射测试（本期只计数）
}

// xmlNoahTympTest NOAH 单个鼓室图测试（参数以子元素承载，非属性）
type xmlNoahTympTest struct {
	Result               string `xml:"Result"`                                                               // 鼓室图分型（A/B/C…）
	Pressure             string `xml:"Pressure"`                                                             // 峰压 daPa（语义等同 100_3 的 Tpp）
	StaticAdmittance     string `xml:"StaticAdmittance>StaticAdmittanceValue>ValueCalculated>Y"`             // 静态导纳
	StaticAdmittanceUnit string `xml:"StaticAdmittance>StaticAdmittanceUnit>AdmittanceUnitCalculated>YUnit"` // 静态导纳单位（MilliMho 等）
	CanalVolume          string `xml:"CanalVolume>Calculated>AdmittanceValueCalculated>Y"`                   // 外耳道容积
	Gradient             string `xml:"Gradient>GradientValue>ValueCalculated>Y"`                             // 梯度
	GradientUnit         string `xml:"Gradient>GradientUnit>AdmittanceUnitCalculated>YUnit"`                 // 梯度单位
	SweepSpeed           string `xml:"MeasurementCondition>SweepSpeed"`                                      // 扫描速度
	ProbeFrequency       string `xml:"MeasurementCondition>ProbeFrequency>Frequency"`                        // 探测音频率 Hz
	Points               []struct {
		Pressure string `xml:"Pressure"` // 压力点 daPa
	} `xml:"AdmittanceCurve>Measured>MeasuredAdmittancePoints>Pt"` // 导纳-压力曲线测点
}

// Extract 抽取鼓室图分型与关键参数、声反射测试计数
func (e *impedanceNoahExtractor) Extract(a Action) (map[string]any, error) {
	var raw xmlImpNoah
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	// 侧别取自 ActionId@DataType：NOAH 格式双耳分两个 Action 保存，Public 内无侧别标识
	side := sideOfDataType(a.DataType)
	// 逐个鼓室图测试转业务键
	tymps := make([]map[string]any, 0, len(raw.Tymps))
	for _, tt := range raw.Tymps {
		tymps = append(tymps, buildNoahTympanogram(tt, side))
	}
	return map[string]any{
		"tympanograms":    tymps,
		"reflexTestCount": len(raw.Reflexes),
	}, nil
}

// buildNoahTympanogram 单个鼓室图的业务键组装（键名与 impedance100_x 归一，CT-03）。
// 不输出 twDaPa：NOAH 的 Gradient 单位声明（CubicCentimeter）与鼓室图宽度量纲（daPa）不符，
// 语义未经真机核定，故原样透传 gradient/gradientUnit 供审计，不臆造 twDaPa 数值
// （TYPED 取 twDaPa 时返回可读未命中，优于回填错值）。
func buildNoahTympanogram(tt xmlNoahTympTest, side string) map[string]any {
	entry := map[string]any{
		"side":                 side,
		"tympType":             tt.Result,
		"tppDaPa":              parseFloat(tt.Pressure),
		"staticAdmittanceMmho": parseFloat(tt.StaticAdmittance),
		"staticAdmittanceUnit": tt.StaticAdmittanceUnit,
		"ecvMl":                parseFloat(tt.CanalVolume),
		"probeToneFrequencyHz": parseFloat(tt.ProbeFrequency),
		"sweepSpeed":           parseFloat(tt.SweepSpeed),
		"gradient":             parseFloat(tt.Gradient),
		"gradientUnit":         tt.GradientUnit,
	}
	// Start/Stop 推导：压力曲线首/末点（与 impedance100_3 同口径，附录 5.6/I-1）
	if len(tt.Points) > 0 {
		entry["startDaPa"] = parseFloat(tt.Points[0].Pressure)
		entry["stopDaPa"] = parseFloat(tt.Points[len(tt.Points)-1].Pressure)
	}
	return entry
}

// sideOfDataType 按 ActionId@DataType 后缀定侧别（Impedance_L → left；Impedance_R → right）
func sideOfDataType(dataType string) string {
	switch {
	case strings.HasSuffix(dataType, "_L"):
		return "left"
	case strings.HasSuffix(dataType, "_R"):
		return "right"
	default:
		return ""
	}
}

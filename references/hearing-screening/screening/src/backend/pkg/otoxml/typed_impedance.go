package otoxml

import (
	"encoding/xml"
	"strconv"
	"strings"
)

func init() {
	extractors = append(extractors, &impedance3Extractor{}, &impedance2Extractor{})
}

// impedance3Extractor 抽取 impedance100_3（xml_trans.md §7，Zodiac 等设备）。
// SM-03 阻抗异常判定所需的鼓室图分型与关键参数走强类型，完整曲线在通用 JSON。
type impedance3Extractor struct{}

// Match 命名空间含 impedance100_3
func (e *impedance3Extractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "impedance100_3")
}

// xmlImp3 命名空间无关映射（local-name 匹配）。
// 侧别键(side):TR-02 已修复,取自 ActionId@DataType 后缀(与 NOAH 抽取器同口径 sideOfDataType)。
// DataType 无 _L/_R 后缀时 side 置空,配了 side 过滤的映射条目会 miss(留待人工)。
type xmlImp3 struct {
	TympTests []struct {
		Device             string `xml:"Device,attr"`
		SerialNo           string `xml:"SerialNo,attr"`
		ProbeToneFrequency string `xml:"ProbeToneFrequency,attr"`
		TympType           string `xml:"TympType,attr"`
		Tw                 string `xml:"Tw,attr"`
		StaticAdmittance   string `xml:"StaticAdmittance,attr"`
		Tpp                string `xml:"Tpp,attr"`
		Ecv                string `xml:"Ecv,attr"`
		SweepSpeed         string `xml:"SweepSpeed,attr"`
		Points             []struct {
			Pressure string `xml:"Pressure,attr"`
		} `xml:"Curve>AdmittancePressurePoint"`
	} `xml:"TympTests>TympTest"`
	ReflexTests []struct{} `xml:"ReflexTests>ReflexTest"`
	ETFPTests   []struct{} `xml:"ETFPTests>ETFPTest"`
}

// Extract 抽取鼓室图分型与关键参数、反射/咽鼓管测试计数。
// CT-03 扩展:startDaPa/stopDaPa 为压力曲线按文档顺序首/末点 Pressure 推导值(I-1),
// sweepSpeed 取 TympTest.SweepSpeed。
// TR-02 修复:侧别取自 ActionId@DataType(与 NOAH 抽取器同口径 sideOfDataType),
// 解决 TYPED 映射配 side 时 typedEntryMatches 因 entry 无 side 键而全部 miss 的问题。
func (e *impedance3Extractor) Extract(a Action) (map[string]any, error) {
	var raw xmlImp3
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	// 侧别推断:Action.DataType 后缀 _L→left, _R→right(与 NOAH 同口径)
	side := sideOfDataType(a.DataType)
	// 逐个鼓室图测试抽取业务字段
	tymps := make([]map[string]any, 0, len(raw.TympTests))
	for _, tt := range raw.TympTests {
		entry := map[string]any{
			"side":                 side,
			"tympType":             tt.TympType,
			"twDaPa":               parseFloat(tt.Tw),
			"staticAdmittanceMmho": parseFloat(tt.StaticAdmittance),
			"tppDaPa":              parseFloat(tt.Tpp),
			"ecvMl":                parseFloat(tt.Ecv),
			"probeToneFrequencyHz": parseFloat(tt.ProbeToneFrequency),
			"sweepSpeed":           parseFloat(tt.SweepSpeed),
			"device":               tt.Device,
			"serialNo":             tt.SerialNo,
		}
		// Start/Stop 推导:压力曲线首/末点 Pressure(附录 5.6/I-1)
		if len(tt.Points) > 0 {
			entry["startDaPa"] = parseFloat(tt.Points[0].Pressure)
			entry["stopDaPa"] = parseFloat(tt.Points[len(tt.Points)-1].Pressure)
		}
		tymps = append(tymps, entry)
	}
	return map[string]any{
		"tympanograms":    tymps,
		"reflexTestCount": len(raw.ReflexTests),
		"etfpTestCount":   len(raw.ETFPTests),
	}, nil
}

// impedance2Extractor 抽取 impedance100_2_Xport（xml_trans.md §6，HIMSA 标准格式）
type impedance2Extractor struct{}

// Match 命名空间含 impedance100_2
func (e *impedance2Extractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "impedance100_2")
}

// xmlImp2 命名空间无关映射
type xmlImp2 struct {
	TympTests []struct {
		Pressure string `xml:"Pressure,attr"`
		Result   string `xml:"Result,attr"`
		TW       string `xml:"TW,attr"`
	} `xml:"TympTest>TTympTest"`
}

// Extract 抽取 Xport 格式鼓室图关键参数
func (e *impedance2Extractor) Extract(a Action) (map[string]any, error) {
	var raw xmlImp2
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	tymps := make([]map[string]any, 0, len(raw.TympTests))
	for _, tt := range raw.TympTests {
		tymps = append(tymps, map[string]any{
			"tympType": tt.Result,
			// 跨版本键归一(CT-03):100_2 的 TTympTest.Pressure 语义=Tpp 等价物(附录 5.6),
			// 统一输出 tppDaPa,使 TYPED 映射同一键在两版格式上取数一致
			"tppDaPa": parseFloat(tt.Pressure),
			"twDaPa":  parseFloat(tt.TW),
		})
	}
	return map[string]any{"tympanograms": tymps}, nil
}

// parseFloat 宽松数值解析：非数值（含 TDaPa 等占位文本）与未定义值返回 nil
func parseFloat(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f == float64(undefinedInt) {
		return nil
	}
	return f
}

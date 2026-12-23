package otoxml

import (
	"encoding/xml"
	"strings"
)

func init() {
	extractors = append(extractors, &dpGramExtractor{}, &teOaeExtractor{})
}

// dpGramExtractor 抽取 DP OAE（xml_trans.md §12.4）。
// D-03 未对齐的复杂字段（Frequency 2 / Single Result 等）不做强类型翻译，由通用 JSON 原始透传（PRD §8.2）。
// 注：OAE 命名空间为协议推断值（无真机样本），Match 按小写子串宽容匹配，接真机后校验。
type dpGramExtractor struct{}

// Match 命名空间含 dpgram（宽容匹配，兼容版本号变化）
func (e *dpGramExtractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "dpgram")
}

// xmlDpGramSession 命名空间无关映射
type xmlDpGramSession struct {
	DpGrams []struct {
		DpGramResult string `xml:"DpGramResult"`
		Timestamp    string `xml:"Timestamp"`
		Points       []struct {
			DpPointResult string `xml:"DpPointResult"`
			F1            string `xml:"F1"`
			F2            string `xml:"F2"`
			DP1Level      string `xml:"DP1Level"`
			DP1Noise      string `xml:"DP1Noise"`
		} `xml:"DpGramPoint48>DpPoint"`
	} `xml:"DpGram"`
}

// Extract 抽取 DpGram 结果与逐点数据（dB10 换算）
func (e *dpGramExtractor) Extract(a Action) (map[string]any, error) {
	var raw xmlDpGramSession
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	grams := make([]map[string]any, 0, len(raw.DpGrams))
	for _, g := range raw.DpGrams {
		// 逐点抽取频率与声级
		points := make([]map[string]any, 0, len(g.Points))
		for _, p := range g.Points {
			points = append(points, map[string]any{
				"pointResult": p.DpPointResult,
				"f1Hz":        parseFloat(p.F1),
				"f2Hz":        parseFloat(p.F2),
				"dp1LevelDb":  div10(parseFloat(p.DP1Level)), // dB10 → dB SPL
				"dp1NoiseDb":  div10(parseFloat(p.DP1Noise)),
			})
		}
		grams = append(grams, map[string]any{
			"result":    g.DpGramResult,
			"timestamp": g.Timestamp,
			"points":    points,
		})
	}
	return map[string]any{"dpGrams": grams}, nil
}

// teOaeExtractor 抽取 TE OAE 频带统计（xml_trans.md §12.6.4）
type teOaeExtractor struct{}

// Match 命名空间含 teoae（宽容匹配）
func (e *teOaeExtractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "teoae")
}

// xmlTeOaeSession 命名空间无关映射
type xmlTeOaeSession struct {
	Curves []struct {
		AccMeas int `xml:"AccMeas"`
		RejMeas int `xml:"RejMeas"`
		Bands   []struct {
			Frequency        string `xml:"Frequency"`
			EmissionStrength string `xml:"EmissionStrength"`
			SNRatio          string `xml:"SNRatio"`
			Accepted         string `xml:"Accepted"`
		} `xml:"BandStatistics"`
	} `xml:"TeOaeCurve"`
}

// Extract 抽取 TE OAE 接受/拒绝计数与频带统计（dB10 换算）
func (e *teOaeExtractor) Extract(a Action) (map[string]any, error) {
	var raw xmlTeOaeSession
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	curves := make([]map[string]any, 0, len(raw.Curves))
	for _, c := range raw.Curves {
		// 逐频带抽取发射强度与信噪比
		bands := make([]map[string]any, 0, len(c.Bands))
		for _, b := range c.Bands {
			bands = append(bands, map[string]any{
				"frequencyHz":        parseFloat(b.Frequency),
				"emissionStrengthDb": div10(parseFloat(b.EmissionStrength)),
				"snRatioDb":          div10(parseFloat(b.SNRatio)),
				"accepted":           b.Accepted,
			})
		}
		curves = append(curves, map[string]any{
			"accepted": c.AccMeas,
			"rejected": c.RejMeas,
			"bands":    bands,
		})
	}
	return map[string]any{"teOaeCurves": curves}, nil
}

// div10 dB10 单位换算；nil 透传
func div10(v any) any {
	if f, ok := v.(float64); ok {
		return f / 10.0
	}
	return nil
}

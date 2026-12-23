package otoxml

import "strings"

// TypedExtractor 单一格式的强类型抽取器
type TypedExtractor interface {
	// Match 判断该抽取器是否处理指定命名空间/根元素
	Match(namespace, rootName string) bool
	// Extract 从 Action 抽取业务字段（入参为整个 Action：NOAH 导抗格式的侧别只存在于
	// ActionId@DataType，不在 Public XML 内）；失败时调用方降级为仅通用 JSON
	Extract(a Action) (map[string]any, error)
}

// extractors 注册表；后续格式抽取器在各自文件 init 中追加
var extractors []TypedExtractor

// ExtractTyped 按命名空间分发强类型抽取；未命中或抽取失败时 typed 为 nil。
func ExtractTyped(a Action) (category string, typed map[string]any) {
	category = Categorize(a.Namespace)
	// 遍历注册表寻找命中的抽取器
	for _, e := range extractors {
		if e.Match(a.Namespace, a.RootName) {
			result, err := e.Extract(a)
			if err != nil {
				return category, nil // 抽取失败降级，通用 JSON 仍然落库
			}
			return category, result
		}
	}
	return category, nil
}

// Categorize 按命名空间归类测量类别（xml_trans.md 各章节格式；
// 前缀子串匹配向后兼容新小版本，OAE 前缀为协议推断值、接真机后校验）
func Categorize(namespace string) string {
	ns := strings.ToLower(namespace)
	switch {
	case strings.Contains(ns, "aud200"):
		return "audiogram"
	case strings.Contains(ns, "impedance100"):
		return "impedance"
	// HIMSA NOAH 导抗格式（Measurement/Admittance/501）：真机 OTOsuite 4.92 + Zodiac 实际导出格式，
	// 与 xml_trans.md §7 的 impedance100_3 并存，同归 impedance 类
	case strings.Contains(ns, "admittance"):
		return "impedance"
	case strings.Contains(ns, "dpgram"), strings.Contains(ns, "dpio"),
		strings.Contains(ns, "teoae"), strings.Contains(ns, "soae"),
		strings.Contains(ns, "probefit"):
		return "oae"
	case strings.Contains(ns, "rem200"):
		return "rem"
	case strings.Contains(ns, "hit200"):
		return "hit"
	case strings.Contains(ns, "videootoscopy"):
		return "video_otoscopy"
	case strings.Contains(ns, "journalentry"):
		return "journal_entry"
	case strings.Contains(ns, "othermeasurement"):
		return "speech_mapping"
	case strings.Contains(ns, "otherinfo"):
		return "other_info"
	default:
		return "unknown"
	}
}

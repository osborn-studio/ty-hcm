package service

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/pkg/otoxml"
)

// tstNsPrefixPattern 命名空间前缀格式(小写字母数字下划线,≤30,PRD §4.3.1 规则1)。
var tstNsPrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,29}$`)

// tstNCNamePattern XML NCName 近似校验(路径逐段,无冒号,PRD §4.3.1 规则3)。
var tstNCNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._\-]*$`)

// tstMappingTransforms 合法换算枚举(G-4)。
var tstMappingTransforms = map[string]bool{
	otoxml.TransformDB10:   true,
	otoxml.TransformDG3600: true,
	otoxml.TransformPCT100: true,
	otoxml.TransformNone:   true,
}

// sideEnumToMappingSide 条目侧别枚举 → 映射 side 字符串(NONE 返回空=typed.side 必须缺省)。
func sideEnumToMappingSide(side hearingtestV1.Side) string {
	switch side {
	case hearingtestV1.Side_LEFT:
		return "left"
	case hearingtestV1.Side_RIGHT:
		return "right"
	default:
		return ""
	}
}

// validateMappingStrict 映射配置严格 schema 校验(PRD §4.3.1 规则 1~5;规则 6 由解析链路运行期执行)。
// 空/空白串返回 (nil, nil)=未配置;违规返回 400 且 message 指明字段。
func validateMappingStrict(raw string, dataType hearingtestV1.DataType, side hearingtestV1.Side) (*otoxml.ItemMapping, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	// 规则5:大小上限 + 未知键拒绝(严格 schema,防手误静默失效)
	if len(trimmed) > tstXMLMappingMaxBytes {
		return nil, adminV1.ErrorBadRequest("映射配置超过8KB上限")
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	dec.DisallowUnknownFields()
	var m otoxml.ItemMapping
	if err := dec.Decode(&m); err != nil {
		return nil, adminV1.ErrorBadRequest("映射配置schema非法(存在未知键或类型错误): %s", err.Error())
	}
	// 规则1:nsPrefix 格式 + source 枚举
	if err := validateMappingHead(&m); err != nil {
		return nil, err
	}
	// 规则2/3/4:按 source 分支
	if err := validateMappingSource(&m, dataType, side); err != nil {
		return nil, err
	}
	return &m, nil
}

// validateMappingHead 规则1:nsPrefix 格式、source 枚举、parserService 保留值。
func validateMappingHead(m *otoxml.ItemMapping) error {
	// nsPrefix 必填且格式合法
	if !tstNsPrefixPattern.MatchString(m.NsPrefix) {
		return adminV1.ErrorBadRequest("映射配置nsPrefix非法(小写字母开头,字母数字下划线,1~30位)")
	}
	// source 枚举
	if m.Source != otoxml.SourceTyped && m.Source != otoxml.SourceGeneric && m.Source != otoxml.SourceRaw {
		return adminV1.ErrorBadRequest("映射配置source非法(仅允许TYPED/GENERIC/RAW)")
	}
	// parserService 本期仅接受内置引擎(计划 §5 范围外决策:TST-04 外部服务 M2 另立)
	if m.ParserService != "" && m.ParserService != otoxml.BuiltinParserService {
		return adminV1.ErrorBadRequest("parserService本期仅支持 %s", otoxml.BuiltinParserService)
	}
	return nil
}

// validateMappingSource 规则2/3/4:按 source 分支校验组合与内容。
func validateMappingSource(m *otoxml.ItemMapping, dataType hearingtestV1.DataType, side hearingtestV1.Side) error {
	switch m.Source {
	case otoxml.SourceTyped:
		// 规则2:typed 必填且 generic 缺省
		if m.Typed == nil || m.Generic != nil {
			return adminV1.ErrorBadRequest("TYPED源要求typed必填且generic缺省")
		}
		return validateTypedRule(m.Typed, side)
	case otoxml.SourceGeneric:
		// 规则3:generic 必填且 typed 缺省
		if m.Generic == nil || m.Typed != nil {
			return adminV1.ErrorBadRequest("GENERIC源要求generic必填且typed缺省")
		}
		return validateGenericRule(m.Generic, true)
	default: // RAW
		// 规则4:typed 缺省;generic 可选(transform 恒 NONE);仅 TEXT 条目
		if m.Typed != nil {
			return adminV1.ErrorBadRequest("RAW源不允许携带typed")
		}
		if dataType != hearingtestV1.DataType_TEXT {
			return adminV1.ErrorBadRequest("RAW源仅允许配置在TEXT类型条目上")
		}
		if m.Generic != nil {
			if m.Generic.Transform != otoxml.TransformNone {
				return adminV1.ErrorBadRequest("RAW源的generic.transform必须为NONE(原始值透传)")
			}
			return validateGenericRule(m.Generic, false)
		}
		return nil
	}
}

// validateTypedRule 规则2:metric/valueKey 注册表约束、side 一致性、toneThr 频点必填。
func validateTypedRule(t *otoxml.TypedRule, side hearingtestV1.Side) error {
	// metric 注册表
	validKeys, ok := otoxml.TypedMetricValueKeys[t.Metric]
	if !ok {
		return adminV1.ErrorBadRequest("typed.metric非法: %s(合法值见强类型键注册表)", t.Metric)
	}
	// valueKey 注册表
	if !validKeys[t.ValueKey] {
		return adminV1.ErrorBadRequest("typed.valueKey非法: %s(不属于metric %s 的合法取值键)", t.ValueKey, t.Metric)
	}
	// side 与条目侧别一致性(条目 NONE → typed.side 必须缺省)
	expected := sideEnumToMappingSide(side)
	if t.Side != expected {
		return adminV1.ErrorBadRequest("typed.side(%s)与条目侧别(%s)不一致", t.Side, expected)
	}
	// conduction 本期仅允许空或 air(T-1 气导族)
	if t.Conduction != "" && t.Conduction != "air" {
		return adminV1.ErrorBadRequest("typed.conduction本期仅支持air(骨导/声场不回填)")
	}
	// toneThr:selector.freqHz 必填正整数
	if t.Metric == "toneThr" && (t.Selector == nil || t.Selector.FreqHz <= 0) {
		return adminV1.ErrorBadRequest("toneThr映射必须提供selector.freqHz(正整数频点)")
	}
	return nil
}

// validateGenericRule 规则3:path 逐段 NCName、transform 枚举、filters 结构(requireTransform=false 供 RAW 分支)。
func validateGenericRule(g *otoxml.GenericRule, requireTransform bool) error {
	// path 非空且逐段 NCName
	if strings.TrimSpace(g.Path) == "" {
		return adminV1.ErrorBadRequest("generic.path必填")
	}
	for _, seg := range strings.Split(g.Path, "/") {
		if !tstNCNamePattern.MatchString(seg) {
			return adminV1.ErrorBadRequest("generic.path段非法: %s", seg)
		}
	}
	// transform 枚举(GENERIC 必填;RAW 分支已强制 NONE)
	if requireTransform && !tstMappingTransforms[g.Transform] {
		return adminV1.ErrorBadRequest("generic.transform非法(仅DB10/DG3600/PCT100/NONE)")
	}
	// nodeFilters:attr 非空、eq/enumIn 二选一
	for _, f := range g.NodeFilters {
		if err := validateAttrFilter(f.Attr, f.Eq, f.EnumIn, "nodeFilters"); err != nil {
			return err
		}
	}
	// ancestorFilters:relPath 逐段 NCName + attr/eq/enumIn
	for _, f := range g.AncestorFilters {
		for _, seg := range strings.Split(f.RelPath, "/") {
			if !tstNCNamePattern.MatchString(seg) {
				return adminV1.ErrorBadRequest("ancestorFilters.relPath段非法: %s", seg)
			}
		}
		if err := validateAttrFilter(f.Attr, f.Eq, f.EnumIn, "ancestorFilters"); err != nil {
			return err
		}
	}
	return nil
}

// validateAttrFilter 过滤器公共校验:attr 非空、eq 与 enumIn 恰好其一。
func validateAttrFilter(attr, eq string, enumIn []string, where string) error {
	if strings.TrimSpace(attr) == "" {
		return adminV1.ErrorBadRequest("%s.attr必填", where)
	}
	hasEq := eq != ""
	hasEnum := len(enumIn) > 0
	// eq/enumIn 二选一(同缺/同有均拒)
	if hasEq == hasEnum {
		return adminV1.ErrorBadRequest("%s的eq与enumIn必须恰好提供其一", where)
	}
	return nil
}

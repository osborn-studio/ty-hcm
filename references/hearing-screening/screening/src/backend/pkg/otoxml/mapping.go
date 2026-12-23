// Package otoxml 条目-XML 映射:配置结构、强类型键注册表(TST-03,PRD §4.3.1)。
// 取数器 Evaluate 与本文件同源(预览与生产回填共用同一实现,"预览即生产行为")。
package otoxml

// 映射取数源(source 字段枚举)
const (
	SourceTyped   = "TYPED"   // 消费强类型抽取结果
	SourceGeneric = "GENERIC" // 通用结构 local-name 路径取数
	SourceRaw     = "RAW"     // 原始值透传(D-03 未确认字段专用,仅 TEXT 条目)
)

// 单位换算(transform 字段枚举,协议 G-4)
const (
	TransformDB10   = "DB10"   // 1/10 dB,÷10
	TransformDG3600 = "DG3600" // 1/10 度,÷10
	TransformPCT100 = "PCT100" // 1/10000,÷10000
	TransformNone   = "NONE"   // 不换算
)

// BuiltinParserService 内置解析引擎标识(TST-04 保留值,本期唯一合法值)
const BuiltinParserService = "builtin-otoxml"

// TypedMetricValueKeys 强类型指标注册表:metric → 合法 valueKey 集合。
// ⚠️ 与本包各 TypedExtractor 输出键联动(CT-02):新增/变更抽取器输出键必须同步本表
// (tympanograms 的 side/startDaPa/stopDaPa/sweepSpeed 为 CT-03 契约键,随阻抗扩展实现)。
var TypedMetricValueKeys = map[string]map[string]bool{
	// 纯音听阈(typed_audiogram.go):按频点取阈值
	"toneThr": {"thresholdDb": true},
	// 鼓室图(typed_impedance.go 的 impedance100_x + typed_impedance_noah.go 的真机 NOAH 格式,
	// 两者输出键归一;NOAH 侧别取自 ActionId@DataType,且不输出 twDaPa——梯度单位语义未核定)
	"tympanograms": {
		"tympType": true, "twDaPa": true, "staticAdmittanceMmho": true,
		"tppDaPa": true, "ecvMl": true, "probeToneFrequencyHz": true,
		"startDaPa": true, "stopDaPa": true, "sweepSpeed": true,
	},
	// DP-Gram(typed_oae.go):总体结果(测点级走 GENERIC/待 D-03 确认)
	"dpGrams": {"result": true},
	// TEOAE(typed_oae.go):接受/拒绝扫描数(频带级走 GENERIC)
	"teOaeCurves": {"accepted": true, "rejected": true},
}

// ItemMapping 条目映射配置(tst_test_items.xml_mapping 反序列化形态,严格 schema)。
type ItemMapping struct {
	NsPrefix      string       `json:"nsPrefix"`                // 命名空间前缀维度(必填,G-2)
	Source        string       `json:"source"`                  // TYPED / GENERIC / RAW
	Typed         *TypedRule   `json:"typed,omitempty"`         // source=TYPED 时必填
	Generic       *GenericRule `json:"generic,omitempty"`       // source=GENERIC 必填;RAW 可选
	ParserService string       `json:"parserService,omitempty"` // 缺省 builtin-otoxml(TST-04)
}

// TypedRule 强类型取数规则。
type TypedRule struct {
	Metric     string         `json:"metric"`               // 指标键(注册表约束)
	Side       string         `json:"side,omitempty"`       // right/left(与条目侧别一致)
	Conduction string         `json:"conduction,omitempty"` // 听阈专用,本期固定 air(T-1)
	Selector   *TypedSelector `json:"selector,omitempty"`   // 指标内定位
	ValueKey   string         `json:"valueKey"`             // 取值键(注册表约束)
}

// TypedSelector 指标内定位(听阈按频点;鼓室图等无需 selector,引擎按 T-2 取最新)。
type TypedSelector struct {
	FreqHz int `json:"freqHz,omitempty"` // 听阈频点(toneThr 必填,正整数)
}

// GenericRule 通用结构 local-name 路径取数规则。
type GenericRule struct {
	Path            string           `json:"path"`                      // Public 根元素下 local-name 路径(斜杠分隔,不绑命名空间 URI)
	Attr            string           `json:"attr,omitempty"`            // 目标属性;缺省=取元素文本
	NodeFilters     []AttrFilter     `json:"nodeFilters,omitempty"`     // 目标节点属性过滤(AND)
	AncestorFilters []AncestorFilter `json:"ancestorFilters,omitempty"` // 祖先节点过滤(曲线级定位,AND)
	Transform       string           `json:"transform"`                 // 单位换算(G-4)
}

// AttrFilter 目标节点属性过滤(eq/enumIn 二选一;enumIn 比对去枚举前缀 G-7)。
type AttrFilter struct {
	Attr   string   `json:"attr"`             // 属性名
	Eq     string   `json:"eq,omitempty"`     // 精确匹配
	EnumIn []string `json:"enumIn,omitempty"` // 枚举族匹配(去前缀比对)
}

// AncestorFilter 祖先节点过滤(relPath 相对被过滤祖先的 local-name 子路径)。
type AncestorFilter struct {
	RelPath string   `json:"relPath"`          // 祖先下的子路径
	Attr    string   `json:"attr"`             // 属性名
	Eq      string   `json:"eq,omitempty"`     // 精确匹配
	EnumIn  []string `json:"enumIn,omitempty"` // 枚举族匹配(去前缀比对)
}

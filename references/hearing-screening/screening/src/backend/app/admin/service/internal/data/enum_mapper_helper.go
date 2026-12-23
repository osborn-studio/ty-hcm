package data

import (
	"github.com/jinzhu/copier"
	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"
)

// enumConverterPairs 返回覆盖 ent 枚举字段 ↔ proto 枚举字段全类型组合的 TypeConverter 集合。
//
// 类缺陷 RR-MAP-01:go-utils/mapper 的 EnumTypeConverter.NewConverterPair() 仅注册指针↔指针对
// (*ENTITY ↔ *DTO),但本仓实际字段布局为「ent 枚举值型(ENTITY,type XStatus string)↔ proto
// optional 枚举指针(*DTO)」。jinzhu/copier 的 TypeConverter 按字段精确类型 (from.Type(),to.Type())
// 查表,值型源字段匹配不到指针型 converter → 枚举值在 List/Get/GetByIDs 经 CopierMapper.ToDTO 时
// 被丢弃(退化为零值,前端表现为该枚举字段返回 null)。
//
// 本助手一次性补齐 value↔ptr / ptr↔value / value↔value / ptr↔ptr 四类组合,使任一 repo 以
// `enumConverterPairs(conv)` 替代 `conv.NewConverterPair()` 即对该枚举字段彻底免疫(无论 proto
// 该字段是否 optional)。新增枚举 repo 须统一用本助手,禁再裸用 NewConverterPair()。
func enumConverterPairs[D ~int32, E ~string](c *mapper.EnumTypeConverter[D, E]) []copier.TypeConverter {
	var (
		zeroE E // ent 枚举值型(源)
		zeroD D // proto 枚举值型(目标)
	)
	// value(E)→ptr(*D):ent 值字段 ↔ proto optional 指针字段(主修复,本仓当前所有枚举命中此路)
	valToPtr := func(e E) *D { return c.ToDTO(&e) }
	// ptr(*D)→value(E):反向(DTO→Entity)
	ptrToVal := func(p *D) E {
		v := c.ToEntity(p)
		if v == nil {
			return ""
		}
		return *v
	}
	// value(E)→value(D):ent 值字段 ↔ proto 非可选值字段(前瞻,当前本仓 enum 均 optional,预留)
	valToVal := func(e E) D {
		p := c.ToDTO(&e)
		if p == nil {
			var z D
			return z
		}
		return *p
	}
	// value(D)→value(E):反向
	dValToEVal := func(d D) E {
		v := c.ToEntity(&d)
		if v == nil {
			return ""
		}
		return *v
	}

	pairs := make([]copier.TypeConverter, 0, 6)
	// ① value↔ptr(主修复)
	pairs = append(pairs, copierutil.NewGenericTypeConverterPair(zeroE, (*D)(nil), valToPtr, ptrToVal)...)
	// ② value↔value(前瞻:proto 非可选枚举)
	pairs = append(pairs, copierutil.NewGenericTypeConverterPair(zeroE, zeroD, valToVal, dValToEVal)...)
	// ③ ptr↔ptr(原 NewConverterPair 覆盖,两端均指针的边缘场景,保留兼容)
	pairs = append(pairs, c.NewConverterPair()...)
	return pairs
}

// enumConverterPairsRenamed 同 enumConverterPairs,但允许对 proto 枚举名做 rename 后再映射。
//
// 适用场景:proto 因 proto3「同一 message 作用域内 enum 值名唯一」约束被迫给枚举加前缀/后缀
// (如 WillingToVisit 的 _VISIT 后缀、FollowUp.RestoreTo 的 RESTORE_ 前缀),而 ent 端 NamedValues 存储值无前缀(如 WILLING)。
// 注:VerifyCodeStatus/LastFollowupResult 已通过「提至文件级作用域 / 去 LF_ 前缀」消除该差异,不再需要本助手。
// 由于 EnumTypeConverter 按名映射(valueMap[ent字符串] / nameMap[proto编号],见三方库源码),
// 前缀不一致会导致 ToDTO 查不到 → 枚举零值化(null)。本助手经 rename 把 proto 名归一为 ent 名
// 后再构造 converter,使 proto 前缀与 ent 无前缀在 mapper 层对齐,任一 repo 一行接入即免疫。
//
// rename 需保证:对每个 proto 枚举名应用后恰好等于对应 ent NamedValues 的存储值。
func enumConverterPairsRenamed[D ~int32, E ~string](
	nameMap map[int32]string,
	valueMap map[string]int32,
	rename func(protoName string) string,
) []copier.TypeConverter {
	// 构造去前缀的 name/value 映射表(key/value 经 rename 归一为 ent 端名)
	renamedName := make(map[int32]string, len(nameMap))
	renamedValue := make(map[string]int32, len(valueMap))
	for k, v := range nameMap {
		renamedName[k] = rename(v)
	}
	for k, v := range valueMap {
		renamedValue[rename(k)] = v
	}
	// 用归一后的表构造 converter,再走 enumConverterPairs 注册全类型组合(RR-MAP-01)
	return enumConverterPairs(mapper.NewEnumTypeConverter[D, E](renamedName, renamedValue))
}

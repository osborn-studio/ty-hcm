// 日名册、普通名册及其统计共享同一份按雇佣生效的用工关系。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// rosterRelation 只含查询窗口内有效的用工类型和半开期间。
type rosterRelation struct {
	span  orgfacts.Period // 与状态和任职的实际交集
	value string          // 核准的用工类型
}

// relationPeriods 按生效日顺序核对完整覆盖，不跨工作或跨缺口沿用旧类型。
func (f *rosterFacts) relationPeriods(j *ent.HcmPerEmployment, span orgfacts.Period) ([]rosterRelation, error) {
	rows := f.relations[j.ID]
	// 只有从未建立独立关系轴的旧工作才使用雇佣初值。
	if len(rows) == 0 {
		return []rosterRelation{{span, j.RelationKind}}, nil
	}
	next := span.From
	var out []rosterRelation
	for _, row := range rows {
		part, ok := rosterClip(span, rosterSpan(row.ValidFrom, row.ValidUntil))
		if !ok {
			continue
		}
		// 重叠、断档均不能签发不准确的查询快照。
		if part.From != next || row.ValueKey == "" {
			return nil, roles.ErrConflict
		}
		next = part.Until
		out = append(out, rosterRelation{part, row.ValueKey})
	}
	return out, rosterDependency(next == span.Until)
}

// relation 按关系变化切分跨日查询，再与公司工号求交，筛选发生在去重和统计前。
func (f *rosterFacts) relation(fact rosterFact, span orgfacts.Period, j *ent.HcmPerEmployment) error {
	parts, err := f.relationPeriods(j, span)
	if err != nil {
		return err
	}
	for _, part := range parts {
		fact.raw.Relation = part.value
		if err := f.staff(fact, part.span, j); err != nil {
			return err
		}
	}
	return nil
}

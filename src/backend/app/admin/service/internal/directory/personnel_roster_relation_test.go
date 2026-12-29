// 日、月名册按同一批生效期间确定用工类型，不用当前值覆盖追溯期间。
package directory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPERRosterRelationPeriods 同一主岗期间内两次变更，审批顺序不影响已生效下一段。
func TestPERRosterRelationPeriods(t *testing.T) {
	j := &ent.HcmPerEmployment{ID: 8, RelationKind: "FULL_TIME"}
	span := orgfacts.Period{From: "2026-12-12", Until: "2027-01-01"}
	f := rosterFacts{relations: map[int64][]*ent.HcmPerTerm{}}
	// 尚未登记独立关系轴的原始档案可以读取雇佣初值。
	first, err := f.relationPeriods(j, span)
	require.NoError(t, err)
	require.Equal(t, []rosterRelation{{span, "FULL_TIME"}}, first)
	// 已有期间时按交集截取，前后边界只计入新段。
	f.relations[j.ID] = relationTimeline()
	actual, err := f.relationPeriods(j, span)
	require.NoError(t, err)
	require.Equal(t, []rosterRelation{
		{orgfacts.Period{From: "2026-12-12", Until: "2026-12-16"}, "FULL_TIME"},
		{orgfacts.Period{From: "2026-12-16", Until: "2026-12-30"}, "PART_TIME"},
		{orgfacts.Period{From: "2026-12-30", Until: "2027-01-01"}, "INTERN"},
	}, actual)
}

// relationTimeline 以工作所属公司的自然日交接。
func relationTimeline() []*ent.HcmPerTerm {
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mid, end := first.AddDate(0, 0, 15), first.AddDate(0, 0, 29)
	return []*ent.HcmPerTerm{
		{ValueKey: "FULL_TIME", ValidFrom: first, ValidUntil: &mid},
		{ValueKey: "PART_TIME", ValidFrom: mid, ValidUntil: &end},
		{ValueKey: "INTERN", ValidFrom: end},
	}
}

// TestPERRosterRelationConflict 关系有重叠、缺口或断尾时不可退回雇佣初值。
func TestPERRosterRelationConflict(t *testing.T) {
	j := &ent.HcmPerEmployment{ID: 8, RelationKind: "FULL_TIME"}
	span := orgfacts.Period{From: "2026-12-12", Until: "2027-01-01"}
	rows := relationTimeline()
	for _, values := range [][]*ent.HcmPerTerm{rows[:2], rows[1:], {rows[0], rows[2]}, {rows[0], rows[1], rows[1], rows[2]}} {
		f := rosterFacts{relations: map[int64][]*ent.HcmPerTerm{j.ID: values}}
		_, err := f.relationPeriods(j, span)
		require.ErrorIs(t, err, roles.ErrConflict)
	}
}

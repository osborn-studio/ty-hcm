// 追溯变更用工类型时，短期兼岗的全部占用也可能恰好落在免占期内。
package server_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0071ExemptHistory 26 日补办 23 日起劳务，仅免 24 至 25 日兼岗，原主岗继续占编。
func TestPER0071ExemptHistory(t *testing.T) {
	a := occupiedHistory71(t)
	part := a.segment7("PART_TIME")
	old := a.seat44(t, part.ID)
	main := a.seat44(t, a.segment7("PRIMARY").ID)
	q := a.action7(1)
	q["relation"], q["occupy"], q["exemptReason"], q["exemptSegments"] = "LABOR", false, "合成历史兼岗免占", []string{part.SegmentNo}
	// 现状和目标分别运行，修复后移除拒绝分支。
	t.Run("拒绝无写入", func(t *testing.T) {
		before := a.history71(t)
		a.reader.call(t, relationChange46, q, 409)
		require.True(t, before == a.history71(t), "拒绝申请后工作、类型、任职、席位或单据变化")
	})
	t.Run("整段只退兼岗", func(t *testing.T) {
		a.apply7(t, a.send7(t, relationChange46, q))
		a.checkHistory71(t, old, main)
	})
}

// occupiedHistory71 建立一份持续主岗和一份已经结束的实占兼岗。
func occupiedHistory71(t *testing.T) *formalMove7 {
	t.Helper()
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.term7(t, "relation_change")
	a.advance7(t, 2)
	p := a.partInput7(true)
	p["effectiveOn"], p["lastDay"] = a.date7(2), a.date7(3)
	a.apply7(t, a.send7(t, postChange45, p))
	a.advance7(t, 4)
	a.reload7()
	return a
}

// history71 比较全部业务行，包含版本和替代号，不在失败日志中输出数据。
func (a *formalMove7) history71(t *testing.T) string {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	b, err := json.Marshal([]any{
		db.HcmPerEmployment.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerSeat.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerTerm.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerSegment.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerBasis.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmCase.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmRevision.Query().Order(ent.Asc("id")).AllX(ctx),
	})
	require.NoError(t, err)
	return string(b)
}

// checkHistory71 原实占保留历史和核准替代号，未选主岗不应变版。
func (a *formalMove7) checkHistory71(t *testing.T, old, main *ent.HcmPerSeat) {
	t.Helper()
	part := a.segment7("PART_TIME")
	now := a.seat44(t, a.segment7("PRIMARY").ID)
	prior := a.db.Client.HcmPerSeat.GetX(a.ctx, old.ID)
	if !part.SeatExempt || part.ExemptRef == nil || now.ID != main.ID || now.Version != main.Version || prior.SupersededBy == nil || !prior.ValidFrom.Equal(old.ValidFrom) || !prior.ValidUntil.Equal(*old.ValidUntil) {
		t.Fatal("兼岗免占丢失历史依据或错误修改了主岗占用")
	}
	if a.db.Client.HcmPerSeat.Query().Where(u.QuotaKey(old.QuotaKey), u.SupersededByIsNil(), u.StateIn("HELD", "USED")).ExistX(a.ctx) {
		t.Fatal("仍存在未退的兼岗占用")
	}
}

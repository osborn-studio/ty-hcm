// 追溯变更用工类型时，短期兼岗的全部占用也可能恰好落在免占期内。
package server_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// TestPER0071ExemptHistory 26 日补办 23 日起劳务，仅免 24 至 25 日兼岗，原主岗继续占编。
func TestPER0071ExemptHistory(t *testing.T) {
	a := occupiedHistory71(t)
	part := a.segment7("PART_TIME")
	old := a.seat44(t, part.ID)
	main := a.seat44(t, a.segment7("PRIMARY").ID)
	q := a.exempt71(1)
	// 相同岗位在兼岗截止后的申请没有交集，不得改写任何事实。
	t.Run("拒绝无写入", func(t *testing.T) {
		before := a.history71(t)
		bad := a.exempt71(4)
		a.reader.call(t, relationChange46, bad, 409)
		require.True(t, before == a.history71(t), "拒绝申请后工作、类型、任职、席位或单据变化")
	})
	t.Run("整段只退兼岗", func(t *testing.T) {
		require.Equal(t, []int{1, 1, 0}, a.used71(t, old))
		sent := a.send7(t, relationChange46, q)
		a.beforeReturn71(t, sent, old)
		// 正式执行及重放均由同一张单核对。
		a.apply7(t, sent)
		require.Equal(t, []int{0, 0, 0}, a.used71(t, old))
		a.checkHistory71(t, old, main)
		a.reviewReturn71(t, old)
	})
}

// reviewReturn71 重新安装后按每个业务日验证批准明细，再经正式核算入口读取。
func (a *formalMove7) reviewReturn71(t *testing.T, old *ent.HcmPerSeat) {
	t.Helper()
	db, _ := guardDB14(t, a.fixture)
	require.NoError(t, migrations.Apply(a.ctx, db))
	const days = `SELECT count(DISTINCT day) FROM hcm_per_seat u
 JOIN hcm_per_evidence e ON (e.tenant_id,e.revision_id)=(u.tenant_id,u.superseded_by)
 CROSS JOIN LATERAL generate_series(u.valid_from,u.valid_until-1,'1 day'::interval) day
 WHERE u.id=$1 AND e.event_key='SEAT_REPLACE' AND per_relation_return(u,e)
 AND day::date >= (e.basis->(u.id::text)->'removed'->0->>'validFrom')::date
 AND day::date < (e.basis->(u.id::text)->'removed'->0->>'validUntil')::date`
	var count int
	require.NoError(t, db.QueryRowContext(a.ctx, days, old.ID).Scan(&count))
	require.Equal(t, 2, count)
	// 预览使用短期直授的实际查阅时刻，业务月份仍取自兼岗。
	a.choose0037(t, "")
	t.Run("核算预检", func(t *testing.T) { a.previewPart65(t, a.segment7("PART_TIME")) })
	a.afterReturn71(t, db, old)
}

// occupiedHistory71 建立一份持续主岗和一份已经结束的实占兼岗。
func occupiedHistory71(t *testing.T) *formalMove7 {
	t.Helper()
	a := beginMoveWithCatalog45(t, formalApplicant0037{}, func(items []object) []object {
		payrollRosterItems(slices.Clone(items))
		return moveCatalog7(items)
	})
	payrollRosterGrant(t, a.fixture, payrollReaderID(t, a.approvalEnv), a.book.TimeZone)
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.term7(t, "relation_change")
	// 在实际开始日办成兼岗，再推进到自然止日之后。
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

// used71 逐日计算有效片，释放历史只计实际覆盖的日期。
func (a *formalMove7) used71(t *testing.T, old *ent.HcmPerSeat) []int {
	t.Helper()
	rows := a.db.Client.HcmPerSeat.Query().Where(u.QuotaKey(old.QuotaKey), u.SupersededByIsNil()).AllX(a.ctx)
	counts := make([]int, 3)
	for i := range counts {
		day, err := time.Parse(time.DateOnly, a.date7(i+2))
		require.NoError(t, err)
		for _, r := range rows {
			if !day.Before(r.ValidFrom) && (r.ValidUntil == nil || day.Before(*r.ValidUntil)) {
				counts[i]++
			}
		}
	}
	return counts
}

// exempt71 只选择本次工作中已经结束的兼岗。
func (a *formalMove7) exempt71(day int) object {
	q := a.action7(day)
	q["relation"], q["occupy"], q["exemptReason"], q["exemptSegments"] = "LABOR", false, "合成历史兼岗免占", []string{a.segment7("PART_TIME").SegmentNo}
	return q
}

// TestPER0071OneDayReturn 变更从兼岗最后一天开始，前一天实占和原主岗不变。
func TestPER0071OneDayReturn(t *testing.T) {
	a := occupiedHistory71(t)
	old := a.seat44(t, a.segment7("PART_TIME").ID)
	main := a.seat44(t, a.segment7("PRIMARY").ID)
	a.apply7(t, a.send7(t, relationChange46, a.exempt71(3)))
	require.Equal(t, []int{1, 0, 0}, a.used71(t, old))
	require.Equal(t, main.Version, a.seat44(t, a.segment7("PRIMARY").ID).Version)
}

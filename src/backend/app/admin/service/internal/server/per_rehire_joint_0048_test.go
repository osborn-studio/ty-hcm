// 同一人两家公司同时在职，甲离职后再入职，资料用途和工号各按实际工作回读。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
)

// TestPER0048FormalRehire 乙公司持续在职期间，甲公司原工作、新工作分别持有独立主号用途。
func TestPER0048FormalRehire(t *testing.T) {
	c := crossExitSetup78(t)
	x, e := c.x, c.first
	a := &formalMove7{formal0037: x, entry: e.job.ValidFrom, job: e.job}
	a.grant44(t, a.reader, "roster", "a")
	ids := x.db.Client.HcmPerProfile.Query().Where(p.PersonID(e.job.PersonID), p.ActiveUntilIsNil()).IDsX(x.ctx)
	require.Len(t, ids, 4)
	e.last = e.job.ValidFrom
	e.issue52(t)
	e.confirmRehire48(t)
	// 旧甲和在职乙的现有使用行必须保持原归属。
	before := c.existingUses48(t)
	other := jobState78(t, x.db.Client, x.ctx, c.second)
	next := c.rehire48(t)
	require.Equal(t, before, c.existingUses48(t))
	other.same(t, jobState78(t, x.db.Client, x.ctx, c.second))
	x.checkWorkUses0037(t, next, ids)
	x.checkWorkUses0037(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, c.second), ids)
	c.workNumbers48(t, next)
}

// existingUses48 按行保留旧工作的资料版本、工作归属及用途期限，不混用本人维度。
func (c *crossExit78) existingUses48(t *testing.T) string {
	db, ctx := c.x.db.Client, c.x.ctx
	rows := db.HcmPerRetention.Query().Where(r.EmploymentIDIn(c.first.job.ID, c.second), r.ProfileIDNotNil()).Order(r.ByID()).AllX(ctx)
	require.Len(t, rows, 8)
	for _, row := range rows {
		if (*row.EmploymentID == c.first.job.ID) != (*row.CompanyKey == "co1") {
			t.Fatal("共用资料挂错工作")
		}
	}
	// 对比全部业务字段，排除 ORM 连接及事务内部状态。
	snapshot, err := json.Marshal(rows)
	require.NoError(t, err)
	return string(snapshot)
}

// rehire48 历史号主已存在，经本人重新确认、报到和查验后另立工作，不走首次发号断言。
func (c *crossExit78) rehire48(t *testing.T) *ent.HcmPerEmployment {
	x := c.x
	db, ctx := x.db.Client, x.ctx
	x.prepareApplicant0037(t, formalApplicant0037{Existing: c.first.job.PersonID, Entry: x.today0037()})
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	// 以返聘本单的独立报到和核验凭据执行。
	r := db.HcmRevision.GetX(ctx, d.RevisionID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: db.HcmPerDocket.GetX(ctx, d.ID), before: r}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	report := a.arrivalRow42(t, a.report42(t, x.day, "返聘本人到岗"))
	check := a.arrivalRow42(t, a.inspect42(t, fmt.Sprint(report.ID), 200))
	a.applyAdded16(t, 0)
	a.checkConfirmation42(t, report, check)
	if db.HcmPerNumberHold.Query().Where(h.RevisionID(r.ID)).ExistX(ctx) {
		t.Fatal("沿用原号仍占新号")
	}
	return db.HcmPerEmployment.Query().Where(j.PersonID(c.first.job.PersonID), j.RevisionID(r.ID)).OnlyX(ctx)
}

// workNumbers48 每段工作主号对应独立标识和期间，公司主号只在同一公司内复用。
func (c *crossExit78) workNumbers48(t *testing.T, next *ent.HcmPerEmployment) {
	db, ctx := c.x.db.Client, c.x.ctx
	old := db.HcmPerEmployment.GetX(ctx, c.first.job.ID)
	second := db.HcmPerEmployment.GetX(ctx, c.second)
	require.Equal(t, 3, db.HcmPerEmployment.Query().Where(j.PersonID(old.PersonID)).CountX(ctx))
	past := c.number48(t, old)
	other := c.number48(t, second)
	current := c.number48(t, next)
	if past.OwnerID != current.OwnerID || other.OwnerID == current.OwnerID || *past.IdentifierID == *current.IdentifierID || old.ValidUntil == nil || !old.ValidUntil.Equal(next.ValidFrom) || next.ValidUntil != nil {
		t.Fatal("返聘混用工作号或重复发号")
	}
}

// number48 工作主号按雇佣取，公司主号按同人同公司另取，不能共用行。
func (c *crossExit78) number48(t *testing.T, job *ent.HcmPerEmployment) *ent.HcmPerStaffUse {
	db, ctx := c.x.db.Client, c.x.ctx
	all := db.HcmPerStaffUse.Query().Where(u.PersonID(job.PersonID), u.CompanyKey(job.EmployerKey), u.ReplacedByIsNil())
	main := all.Clone().Where(u.Role("COMPANY"), u.EmploymentIDIsNil(), u.ValidUntilIsNil()).OnlyX(ctx)
	use := all.Where(u.Role("WORK"), u.EmploymentID(job.ID)).OnlyX(ctx)
	require.Equal(t, main.OwnerID, use.OwnerID)
	require.NotNil(t, use.IdentifierID)
	require.True(t, use.ValidFrom.Equal(job.ValidFrom))
	require.Equal(t, job.ValidUntil, use.ValidUntil)
	return use
}

// confirmRehire48 在次日零时收权，避免次日中午超出首次发单的 24 小时授权。
func (e *formalExit52) confirmRehire48(t *testing.T) {
	t.Helper()
	q := entryAction(e.ready, "CONFIRM_EXIT")
	e.checker.call(t, approvalPath+"preview", q, 409)
	task := e.pendingCut52(t)
	start, err := time.ParseInLocation(time.DateOnly, e.last.AddDate(0, 0, 1).Format(time.DateOnly), e.zone)
	require.NoError(t, err)
	e.offset.Store(int64(time.Until(start)))
	ensure(t, e.runCut(t, task))
	// 旧工作确认重放不能产生第二次截止或污染返聘。
	done := approvalConfirm(t, e.checker, q)
	again := e.checker.call(t, approvalPath+"change", q, 200)
	require.Equal(t, "APPLIED", done["execution"])
	require.Equal(t, done["executionVersion"], again["executionVersion"])
}

// 正式发单的待到岗单，原经办离任后由门店查验并确认。全程走真实发单、审批、报到和派发接口。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/pkg/entgo/viewer"
)

// storeVisit16 取本次核准的原单，报到、查验和派发都由门店到岗确认人办理，不借用原经办身份。
func (f *planDateFlow) storeVisit16(store *fixture) *registeredExecution {
	// 两层都复制，换读取人时不能改掉原经办。
	env, base := *f.approvalEnv, *f.matchEnv
	base.reader = store
	env.matchEnv = &base
	d := f.db.Client.HcmPerDocket.GetX(f.ctx, f.doc.ID)
	sample := &takeoverSample{approvalEnv: &env, officer: store, docket: d, before: f.db.Client.HcmRevision.GetX(f.ctx, d.RevisionID)}
	return &registeredExecution{takeoverSample: sample, ready: f.approved}
}

// arriveToday16 门店当天报到并查验原件，再用列表上的当前版本确认到岗，必须当场办结。
func (f *planDateFlow) arriveToday16(t *testing.T, a *registeredExecution) {
	t.Helper()
	report := a.arrivalRow42(t, a.report42(t, f.today0037(), "16"))
	a.inspect42(t, fmt.Sprint(report.ID), 200)
	row := pageList1(t, a.officer, "entries", object{"keyword": f.person.Name})
	out := approvalConfirm(t, a.officer, entryAction(row, "DISPATCH"))
	// 停在待核对就是没办成。
	require.Equal(t, "APPLIED", out["execution"])
	require.True(t, f.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.RevisionID(a.before.ID)).ExistX(f.ctx))
}

// priorEntry16 离任人当年的入职修订。一个入职修订只有一份工作，不能借用待到岗员工的修订。
func (a *registeredExecution) priorEntry16(t *testing.T) *ent.HcmRevision {
	t.Helper()
	ctx, old := viewer.NewSystemViewerContext(t.Context()), a.before
	tx, err := a.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(old.BookID).SetBusinessCode("PER").SetCompanyKey("co1").SetObjectKey("prior-entry").SaveX(ctx)
	// 只留已批准的修订，离任人的旧入职不进入本次在办单据。
	r := tx.HcmRevision.Create().SetTenantID(1).SetBookID(old.BookID).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(old.OwnerMemberID).
		SetOwnerBindingID(old.OwnerBindingID).SetFormKey("entry").SetFormVersion("1").SetBusinessDate(old.BusinessDate.AddDate(-1, 0, 0)).
		SetPayload([]byte("{}")).SetSnapshot([]byte("{}")).SetNillableFlowRuleID(old.FlowRuleID).SetApprovalState("APPROVED").
		SetSubmittedAt(time.Now()).SetSubmitterBindingID(old.OwnerBindingID).SetAcceptNo("prior-entry").SaveX(ctx)
	require.NoError(t, tx.Commit())
	return r.Unwrap()
}

// leaveOwner16 原经办收回经办权、结束工作和账号绑定，与实际离职办结后的状态一致。
func (a *registeredExecution) leaveOwner16(t *testing.T, end time.Time) {
	t.Helper()
	a.revokeEntry0016(t)
	ctx, db, prior := viewer.NewSystemViewerContext(t.Context()), a.db.Client, a.priorEntry16(t)
	person := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(prior.BookID).SetRevisionID(prior.ID).SetPersonKey("m1").
		SetPersonNo("old01").SetDisplayName("原经办").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	old := &registeredExecution{takeoverSample: &takeoverSample{approvalEnv: a.approvalEnv, before: prior}}
	old.endedJob16(t, person.ID, end)
	// 工作结束与账号原绑定终止分别有据。
	db.HcmPersonBinding.UpdateOneID(a.before.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
}

// TestPER0016LeftStoreArrival 原经办在职和离任都不影响门店当天查验后确认到岗。
func TestPER0016LeftStoreArrival(t *testing.T) {
	for _, left := range []bool{false, true} {
		t.Run(fmt.Sprintf("离任%t", left), func(t *testing.T) {
			f := newPlanDateFlow(t, 0)
			a := f.storeVisit16(reviewAgent28(t, f.formal0037, "store", "execute", "entry"))
			if left {
				end, err := time.Parse(time.DateOnly, f.today0037())
				require.NoError(t, err)
				a.leaveOwner16(t, end)
			}
			f.arriveToday16(t, a)
		})
	}
}

// TestPEREntryPlanDateMovedArrival 延后改期落实后，到新日期由门店查验并当场办成入职，不再按原日对照。
func TestPEREntryPlanDateMovedArrival(t *testing.T) {
	f := newPlanDateFlow(t, 1)
	next := f.doc.EffectiveOn.AddDate(0, 0, 1)
	store := reviewAgent28(t, f.formal0037, "store")
	// 办理日要推到两天后，门店授权从发单当天起一直覆盖到那一天。
	dated := &formalMove7{formal0037: f.formal0037, entry: f.doc.EffectiveOn.AddDate(0, 0, -1)}
	for _, action := range []string{"execute", "entry"} {
		dated.grant7(t, store, action, "a")
	}
	// 授权后重新登录，才带上新的服务资格。
	store = perLoginHTTP(t, f.fixture, store.login)
	store.http = f.reader.http
	f.checkExpiryLookup41(t, f.intake, f.doc, next.Format(time.DateOnly))
	// 原经办到那一天也须仍有资格，短期授权换成覆盖新日期的。只失去授权而没有离任的，不能沿用原批准到岗。
	a := f.storeVisit16(store)
	a.revokeEntry0016(t)
	dated.grant7(t, f.reader, "entry", "a")
	f.choose0037(t, next.Format(time.DateOnly))
	f.arriveToday16(t, a)
}

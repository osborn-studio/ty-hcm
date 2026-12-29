// 清除后恢复工作，按员工资料与工资卡各自的正式入口补齐。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0055RestoreMissing P105 缺件先恢复工作，再由独立审批人和核对人采用新证卡。
func TestPER0055RestoreMissing(t *testing.T) {
	for _, mode := range []string{"revoke", "future"} {
		t.Run(mode, func(t *testing.T) { restoreMissing55(t, mode) })
	}
}

// restoreMissing55 撤销或延后均须先恢复主岗再补资料。
func restoreMissing55(t *testing.T, mode string) {
	t.Helper()
	a, done := clearedExit55(t)
	last := ""
	if mode == "future" {
		last = a.last.AddDate(0, 0, 4).Format(time.DateOnly)
	}
	person := a.job.PersonID
	id, card := a.current26(t, person, "ID"), a.cardCurrent27(t, person)
	old := []int64{*id.SecretID, *card.SecretID}
	a.purgedProfile55(t, old)
	sent := approvalConfirm(t, a.reader, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	require.Nil(t, a.db.Client.HcmPerEmployment.GetX(a.ctx, a.job.ID).ExitRef)
	a.purgedProfile55(t, old)
	// 本人新原件必须经独立核对，不能从已清除资料恢复。
	a.newDocument55(t)
	a.newCard55(t)
	require.NotEqual(t, id.ID, a.current26(t, person, "ID").ID)
	require.NotEqual(t, card.ID, a.cardCurrent27(t, person).ID)
	a.purgedProfile55(t, old)
}

// clearedExit55 从昨日入职和确认离职开始，以定时任务的时点推进至到期。
func clearedExit55(t *testing.T) (*formalExit52, object) {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Shanghai")
	ensure(t, err)
	yesterday := time.Now().In(zone).AddDate(0, 0, -1).Format(time.DateOnly)
	x := startFormalWith0037(t, formalOptions0037{Entry: yesterday, Extend: func(items []object) []object {
		return followupHandleExtend(formalExitCatalog52(cardCatalog27(profileCatalog26(items))))
	}})
	profileRule26(t, x)
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{Identity: document0037(71)}))
	// 核结、恢复、补卡分开授权，另一人确认和核对。
	for _, act := range []string{"handle", "restore_exit", "card_edit"} {
		a.grant52(t, a.maker.User.UserID, act)
	}
	for _, act := range []string{"confirm_exit", "restore_exit_approve", "card_check"} {
		a.grant52(t, a.account, act)
	}
	a.last = a.job.ValidFrom
	a.issue52(t)
	done := approvalConfirm(t, a.checker, entryAction(a.ready, "CONFIRM_EXIT"))
	a.settlementBoundary56(t)
	return a, done
}

// purgedProfile55 历史版本不再提供可用密文。
func (a *formalExit52) purgedProfile55(t *testing.T, ids []int64) {
	t.Helper()
	require.Equal(t, len(ids), a.db.Client.HcmPerSecret.Query().Where(s.IDIn(ids...), s.EraseState("PURGED"), s.CipherIsNil()).CountX(a.ctx))
}

// newDocument55 本人证件与原标记相同，上传两面及证明后由另一人审批。
func (a *formalExit52) newDocument55(t *testing.T) {
	t.Helper()
	person := a.job.PersonID
	basis := a.basisProfile26(t, person, "ID")
	tc := identityCase26{field: "ID", kind: "CN_ID", value: document0037(71)}
	// 已清除的旧件不可代替本次证件两面，只有更正说明和证明不得送审。
	a.reader.call(t, profilePath26+"identity", identityInput26(t, tc, basis), 409)
	raw := draftImage(t)
	base := cardUploadBase27(cardUpload27Input{personID: fmt.Sprint(person), basis: basis["basis"].(string), requestID: rand.Text(), edition: 1, raw: raw})
	base["purpose"], base["category"] = "ID", "ID_BOTH"
	photo := runMaterialUpload27(t, a.reader, base, raw)
	out, receipt := a.submitMaterial26(t, person, tc, raw)
	require.Equal(t, out["caseId"], photo["caseId"])
	a.approveMaterial26(t, out, receipt, raw)
	current := a.current26(t, person, "ID")
	require.Equal(t, out["revisionId"], fmt.Sprint(*current.RevisionID))
	a.assertDocument26(t, tc, current)
}

// newCard55 首次退回后仍不能发薪，再补交并由独立核对人验照采用。
func (a *formalExit52) newCard55(t *testing.T) {
	t.Helper()
	person := a.job.PersonID
	read := object{"personId": fmt.Sprint(person)}
	c := cardCase27{x: a.formal0037, person: person, old: a.cardCurrent27(t, person), read: read, basis: a.reader.call(t, cardPath27+"basis", read, 200)}
	in := c.submitBody27(c.uploadCard27(t, 1, draftImage(t)))
	out := a.submit27(t, in, person)
	item := a.cardItem27(t, a.checker, read, out)
	back := object{"personId": read["personId"], "requestId": rand.Text(), "reviewId": item["reviewId"], "generation": item["generation"], "basis": item["basis"], "reason": "请重新确认本人卡"}
	require.Equal(t, "RETURNED", a.checker.call(t, cardPath27+"return", back, 200)["state"])
	require.Equal(t, c.old.ID, a.cardCurrent27(t, person).ID)
	a.purgedProfile55(t, []int64{*c.old.SecretID})
	a.requireNoCard55(t, person)
	a.resubmitCard55(t, in, read)
}

// requireNoCard55 退回后发薪侧仍然没有可选用的卡。
func (a *formalExit52) requireNoCard55(t *testing.T, person int64) {
	t.Helper()
	q := data.CardQuery{Tenant: a.job.TenantID, Person: person, At: time.Now().UTC()}
	_, err := data.CurrentCard(a.ctx, a.db.Client, q)
	require.ErrorIs(t, err, roles.ErrNotFound)
}

// resubmitCard55 重新提交的核对必须使用新代次。
func (a *formalExit52) resubmitCard55(t *testing.T, in, read object) {
	t.Helper()
	person := a.job.PersonID
	in["requestId"] = rand.Text()
	again := a.submit27(t, in, person)
	next := a.cardItem27(t, a.checker, read, again)
	// 已清除的旧卡没有可交付内容，仅核对本次提交的新卡和原照。
	shot := a.viewCardBody27(t, next, read)
	require.Equal(t, in["bank"], shot["bank"])
	require.Equal(t, in["number"], shot["number"])
	require.NotContains(t, shot, "oldBank")
	require.NotContains(t, shot, "oldNumber")
	require.Equal(t, "APPLIED", a.checker.call(t, cardPath27+"confirm", cardConfirm27(read, next), 200)["state"])
	current, err := data.CurrentCard(a.ctx, a.db.Client, data.CardQuery{Tenant: a.job.TenantID, Person: person, At: time.Now().UTC()})
	ensure(t, err)
	require.Equal(t, a.cardCurrent27(t, person).ID, current.ProfileID)
}

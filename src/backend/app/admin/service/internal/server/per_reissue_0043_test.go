// 从切换后的正式发单进入重新填写，禁用旧来源，原单结束版本必须来自数据库。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"testing"
)

const reissuePath43 = "enterprise-personnel-reissue/reopen"

// reissueRequest43 只交原单与看到的结束版，不能自行指定经办、资料或新登记号。
func reissueRequest43(row *ent.HcmPerDocket) object {
	return object{"caseId": fmt.Sprint(row.CaseID), "endVersion": fmt.Sprint(row.Version), "requestId": rand.Text()}
}

// TestPER0043ReissueOpen 未办结的单据不能重开，入口也不允许非本店办理人枚举单号。
func TestPER0043ReissueOpen(t *testing.T) {
	x := startFormal0037(t)
	row := x.register0037(t)
	q := reissueRequest43(row)
	x.reader.call(t, reissuePath43, q, 409)
	x.checker.call(t, reissuePath43, q, 403)
	require.Equal(t, 1, x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY")).CountX(x.ctx))
}

// TestPER0043FormalReissue P58 原经办以外的本店 HR 重开，空库正式启用上级后再发单。
func TestPER0043FormalReissue(t *testing.T) {
	x := startFormal0037(t)
	other := x.approvalAgent(t, "entry", "verify")
	row := x.register0037(t)
	v, ap := x.approve0037(t, row)
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	reasonVault0016(t, v.reader)
	q := cancel0017(ap, "NO_SHOW")
	q["reason"] = "已与本人及店长核实确实未到"
	require.Equal(t, "TERMINATED", approvalConfirm(t, v.reader, q)["execution"])
	old := x.db.Client.HcmPerDocket.GetX(x.ctx, row.ID)
	require.Equal(t, "CANCELLED", old.Stage)
	x.reissue43(t, other, old)
}

// reissue43 过期版本、无权、重传、另一办理人重复点击分别检查。
func (x *formal0037) reissue43(t *testing.T, other *fixture, old *ent.HcmPerDocket) {
	t.Helper()
	q := reissueRequest43(old)
	q["endVersion"] = fmt.Sprint(old.Version - 1)
	other.call(t, reissuePath43, q, 409)
	q = reissueRequest43(old)
	x.checker.call(t, reissuePath43, q, 403)
	got := other.call(t, reissuePath43, q, 200)
	require.Equal(t, got, other.call(t, reissuePath43, q, 200))
	require.Equal(t, got, x.reader.call(t, reissuePath43, reissueRequest43(old), 200))
	x.verifyReissue43(t, old, got)
	// 重开人撤权后，不能凭之前的受理号再查这张新单。
	next := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(old.CaseID)).OnlyX(x.ctx)
	(&takeoverSample{approvalEnv: x.approvalEnv, docket: next}).revokeEntry0016(t)
	other.call(t, reissuePath43, q, 403)
}

// verifyReissue43 本人入口、材料及审批按新单建立，原单不得续期或复活。
func (x *formal0037) verifyReissue43(t *testing.T, old *ent.HcmPerDocket, got object) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, 2, db.HcmPerDocket.Query().Where(d.Kind("ENTRY")).CountX(ctx))
	next := db.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(old.CaseID)).OnlyX(ctx)
	require.Equal(t, object{"newCaseId": fmt.Sprint(next.CaseID)}, got)
	require.Equal(t, "VERIFY", next.Stage)
	require.Equal(t, next.RevisionID, nameSetEvidence0037(x, next).RevisionID)
	require.Equal(t, "DRAFT", db.HcmRevision.GetX(ctx, next.RevisionID).ApprovalState)
	require.Equal(t, old.Version, db.HcmPerDocket.GetX(ctx, old.ID).Version)
	// 核对原入口已关闭，新入口没有借用旧单登记。
	before := db.HcmPerEntryAccess.Query().Where(a.CaseID(old.CaseID), a.State("CANCELLED")).OnlyX(ctx)
	after := db.HcmPerEntryAccess.Query().Where(a.CaseID(next.CaseID)).OnlyX(ctx)
	require.Equal(t, "CANCELLED", before.State)
	require.Equal(t, before.UserID, after.UserID)
	require.NotEqual(t, before.RegistrationID, after.RegistrationID)
	require.Equal(t, "WRITABLE", after.State)
	compareForms43(t, old, next)
}

// compareForms43 新单的合法副本必须独立，旧确认、核验结论和代理人不随原件复制。
func compareForms43(t *testing.T, old, next *ent.HcmPerDocket) {
	t.Helper()
	var from, to data.FormContent
	ensure(t, json.Unmarshal(old.Form, &from))
	ensure(t, json.Unmarshal(next.Form, &to))
	require.Positive(t, to.Offer)
	require.NotEqual(t, from.Offer, to.Offer)
	require.Zero(t, to.Truth)
	require.Zero(t, to.ProxyBy)
	// 仅保留可用原件，普通值也应有独立副本。
	require.True(t, to.Originals.Valid("APPROVAL"))
	require.Positive(t, to.Card.ID)
	require.Equal(t, next.RevisionID, to.Revision)
	for _, k := range []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo"} {
		require.Positive(t, to.Fields[k].Ref, k)
		require.NotEqual(t, from.Fields[k].Ref, to.Fields[k].Ref, k)
	}
}

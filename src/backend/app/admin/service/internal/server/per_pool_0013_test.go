// 用已接入的真实登记、审批池和底层授权检查资料设置的在途重算。
package server_test

import (
	"crypto/rand"
	"net/http"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// manager13 管理员按核准目录登记的可转授管理身份绑定自然人。绑定键与目录不符时管理员不能再办理直授权面板。
func manager13(t *testing.T, f *fixture) uint32 {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	uid := db.User.Query().Where(user.Username(f.login["username"].(string))).OnlyIDX(ctx)
	if !db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(uid))).ExistX(ctx) {
		binding := db.HcmPersonBinding.Create().SetUserID(int64(uid)).SetPersonKey("admin-verified").
			SetBoundAt(time.Now().Add(-time.Minute)).SetEvidenceRef("approved").SaveX(ctx)
		db.HcmAssignment.UpdateOne(db.HcmAssignment.Query().OnlyX(ctx)).SetBindingID(binding.ID).ExecX(ctx)
	}
	return db.Membership.Query().Where(membership.UserID(uid)).OnlyIDX(ctx)
}

// stewardPool13 临时密封器只用于本组合成身份的指定和确认。
func stewardPool13(t *testing.T, a *approvalEnv) {
	t.Helper()
	// 本例随后要以管理员身份撤销直授，绑定须与核准目录的管理身份一致。
	manager13(t, a.fixture)
	a.token = perLoginHTTP(t, a.fixture, a.login).token
	vault := vault13(t)
	for _, f := range []*fixture{a.fixture, a.reader} {
		next := f.http
		f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(directory.WithFieldVault(r.Context(), vault)))
		})
	}
	ids := []uint32{member13(t, a.reader, false), member13(t, a.checker, false)}
	q := object{"companyKey": "co1", "memberIds": ids, "reason": "合成组", "requestKey": rand.Text(), "updateMask": "memberIds"}
	a.call(t, fieldsPath13+"stewards/set", q, 200)
}

// impactPool13 同一份变更只涉及店长查看，不应剥夺现有办理人的资格。返回的请求尚不能直接保存。
func impactPool13(t *testing.T, a *approvalEnv, scope object, eligible int) object {
	t.Helper()
	old := a.reader.call(t, fieldsPath13+"read", scope, 200)
	q := object{"scope": scope, "companyVersion": old["companyVersion"], "mode": "INDEPENDENT", "data": old["data"], "updateMask": "data,mode"}
	matrixCells13(q, "storeView")["salary"] = "read"
	p := preview13(t, a.reader, q)
	if p["inProgress"] != float64(1) || p["eligible"] != float64(eligible) || p["blocked"] != float64(1-eligible) {
		t.Errorf("在途人数与真实办理来源不一致，范围 %v，人数 %v，受阻 %v", scope, p["eligible"], p["blocked"])
	}
	return q
}

// storeScope13 门店 4001 的独立设置。
var storeScope13 = object{"companyKey": "co1", "orgId": 4001}

// companyScope13 公司级设置，独立店不受影响，其余门店一并重算。
var companyScope13 = object{"companyKey": "co1"}

// TestPER0013RealPool 变更办理阶段或撤销入池来源都要重新预览，同人后来重获授权也不继承旧任务。
func TestPER0013RealPool(t *testing.T) {
	a, draft, _ := docketTerms14(t)
	stewardPool13(t, a.approvalEnv)
	// 待提交阶段只有当前经办能送审。
	previous := impactPool13(t, a.approvalEnv, storeScope13, 1)
	impactPool13(t, a.approvalEnv, companyScope13, 1)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.reader.call(t, fieldsPath13+"save", previous, 409)
	// 送审后在途人数取自真实审批池：当前有资格的审批人与预览人数一致。
	pending := impactPool13(t, a.approvalEnv, storeScope13, 1)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 200)
	id := revokePoolApprover13(t, a.approvalEnv)
	// 撤销入池来源后旧预览失效，在途单据无人可办并提示受阻。
	a.reader.call(t, fieldsPath13+"save", pending, 409)
	impactPool13(t, a.approvalEnv, storeScope13, 0)
	impactPool13(t, a.approvalEnv, companyScope13, 0)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	// 同人重新获权得到的是另一份来源，不能继承撤销前的旧待办。
	perDirect(t, a.fixture, id, "term_approve")
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	for _, scope := range []object{storeScope13, companyScope13} {
		blocked := impactPool13(t, a.approvalEnv, scope, 0)
		a.reader.call(t, fieldsPath13+"save", blocked, 409)
	}
}

// revokePoolApprover13 通过实际目录操作撤销该份审批资格，保留原账号供重新授权。
func revokePoolApprover13(t *testing.T, a *approvalEnv) float64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	g := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.term_approve")).OnlyX(ctx)
	revoke := directRequest(t, a.fixture, float64(g.UserID), "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, revoke)
	return float64(g.UserID)
}

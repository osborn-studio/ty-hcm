// 用已接入的真实登记、审批池和底层授权检查资料设置的在途重算。
package server_test

import (
	"crypto/rand"
	"net/http"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// stewardPool13 临时密封器只用于本组合成身份的指定和确认。
func stewardPool13(t *testing.T, a *approvalEnv) {
	t.Helper()
	member13(t, a.fixture, true)
	a.fixture.token = perLoginHTTP(t, a.fixture, a.fixture.login).token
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

// impactPool13 同一份变更只涉及店长查看，不应剥夺现有办理人的资格。
func impactPool13(t *testing.T, a *approvalEnv, count int) object {
	t.Helper()
	scope := object{"companyKey": "co1", "orgId": 4001}
	old := a.reader.call(t, fieldsPath13+"read", scope, 200)
	q := object{"scope": scope, "companyVersion": old["companyVersion"], "mode": "INDEPENDENT", "data": old["data"], "updateMask": "data,mode"}
	matrixCells13(q, "storeView")["salary"] = "read"
	p := preview13(t, a.reader, q)
	if p["inProgress"] != float64(1) || p["eligible"] != float64(count) || p["blocked"] != float64(1-count) {
		t.Errorf("在途人数与真实办理来源不一致，人数 %v，受阻 %v", p["eligible"], p["blocked"])
	}
	return q
}

// TestPER0013RealPool 变更办理阶段或撤销入池来源都要重新预览，同人后来重获授权也不继承旧任务。
func TestPER0013RealPool(t *testing.T) {
	a, draft, _ := docketTerms14(t)
	stewardPool13(t, a.approvalEnv)
	previous := impactPool13(t, a.approvalEnv, 1)
	approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.reader.call(t, fieldsPath13+"save", previous, 409)
	pending := impactPool13(t, a.approvalEnv, 1)
	ctx := viewer.NewSystemViewerContext(t.Context())
	g := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.term_approve")).OnlyX(ctx)
	revoke := directRequest(t, a.fixture, float64(g.UserID), "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, revoke)
	a.reader.call(t, fieldsPath13+"save", pending, 409)
	impactPool13(t, a.approvalEnv, 0)
	perDirect(t, a.fixture, float64(g.UserID), "term_approve")
	blocked := impactPool13(t, a.approvalEnv, 0)
	a.reader.call(t, fieldsPath13+"save", blocked, 409)
}

// 以同一企业的两家品牌为样本，走真实 Kratos 开账与切换。
package server_test

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// bookOrgSample 关联原首管、集团根和原账套，子品牌没有独立租户。
func bookOrgSample(t *testing.T, f *fixture) (uint32, uint32) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	root := db.OrgUnit.Create().SetTenantID(1).SetName("合成集团").SetCode("ROOT").SetType("COMPANY").SaveX(ctx)
	b := db.HcmBook.Query().OnlyX(ctx)
	db.HcmProvision.Create().SetTenantID(1).SetRootOrgID(int64(root.ID)).SetInitialBookID(b.ID).
		SetAdminUserID(1).SetState("ACTIVE").SetKind("GROUP").SetTimeZone(b.TimeZone).
		SetCustomerKey("approved-1").SetRequestKey("seed").SetOperator("setup").SetEvidence("review").SetDigest("test").ExecX(ctx)
	db.HcmBookOrg.Create().SetTenantID(1).SetBookID(b.ID).SetOrgID(int64(root.ID)).SetPurpose("SUMMARY").
		SetBusiness("HR").SetIncludeChildren(true).SetValidFrom(time.Now().Add(-time.Hour)).SetEvidence("approved").ExecX(ctx)
	a := db.OrgUnit.Create().SetTenantID(1).SetParentID(root.ID).SetCode("A").SetName("品牌甲").SetType("COMPANY").SaveX(ctx)
	c := db.OrgUnit.Create().SetTenantID(1).SetParentID(root.ID).SetCode("B").SetName("品牌乙").SetType("COMPANY").SaveX(ctx)
	return a.ID, c.ID
}

// approvedOpening 对照服务端独立批准的开账人、首管和组织。
func approvedOpening(t *testing.T, f *fixture) []object {
	a, b := bookOrgSample(t, f)
	items := []object{}
	for n, id := range []uint32{a, b, a} {
		items = append(items, object{"tenantId": 1, "operatorId": 1, "memberId": 1, "epoch": 1, "approvalId": fmt.Sprintf("grant%d", n),
			"from": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339), "until": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
			"orgId": id, "adminId": 1, "adminMemberId": 1, "adminEpoch": 1, "business": "HR", "purpose": "PRIMARY", "includeChildren": true, "evidence": "独立核准第1版"})
	}
	path := filepath.Join(t.TempDir(), "approved.json")
	raw, err := json.Marshal(items)
	ensure(t, err)
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv("PLAT_BOOK_APPROVAL_FILE", path)
	return items
}

// bookPayload 只提交已批准组合中企业端可见的字段。
func bookPayload(item object, code string) object {
	req := object{"code": code, "name": "品牌账套" + code, "requestKey": "request-" + code}
	for _, k := range []string{"approvalId", "orgId", "adminId", "from", "until"} {
		req[k] = item[k]
	}
	return req
}

// TestBookOpening 真实开账、重复回执、冲突及未核准请求都不改变原组织。
func TestBookOpening(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	if len(f.call(t, "books", nil, 200)["openings"].([]any)) != 3 {
		t.Fatal("组合数量错误")
	}
	req := bookPayload(rows[0], "A")
	req["adminId"] = 0
	f.call(t, "books", req, 403)
	req["adminId"] = 1
	a := f.call(t, "books", req, 200)
	if f.call(t, "books", req, 200)["id"] != a["id"] {
		t.Fatal("同一开账回执改变")
	}
	req["name"] = "另一个名字"
	f.call(t, "books", req, 409)
	b := f.call(t, "books", bookPayload(rows[1], "B"), 200)
	f.call(t, "books", bookPayload(rows[2], "conflict"), 409)
	checkBooks(t, f, a, b)
}

// checkBooks 一次登录的选账不得影响另一登录，汇总与两个品牌共用三个节点。
func checkBooks(t *testing.T, f *fixture, a, b object) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	if db.OrgUnit.Query().CountX(ctx) != 3 || db.HcmBook.Query().CountX(ctx) != 3 || db.HcmBookOrg.Query().Where(hcmbookorg.Purpose("PRIMARY")).CountX(ctx) != 2 {
		t.Fatal("组织或账套重复")
	}
	checkSessionChoice(t, f, a, b)
}

// checkSessionChoice 同一账号两次独立登录使用不同的选择。
func checkSessionChoice(t *testing.T, f *fixture, a, b object) {
	first := f.token
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	if f.call(t, "me", nil, 200)["homePath"] != "/app/books" {
		t.Fatal("多账套未待选")
	}
	if len(f.call(t, "books", nil, 200)["items"].([]any)) != 3 {
		t.Fatal("候选缺失")
	}
	old := f.token
	f.token = f.call(t, "books/select", object{"bookId": a["id"]}, 200)["access_token"].(string)
	if f.call(t, "books", nil, 200)["selectedId"] != a["id"] {
		t.Fatal("未选中品牌")
	}
	f.token = old
	f.call(t, "me", nil, 401)
	f.token = first
	if id := f.call(t, "books", nil, 200)["selectedId"]; id == a["id"] || id == b["id"] || id == nil {
		t.Fatal("原会话被另一窗口改变")
	}
}

// TestBookRecipient 旧审批缺少受任首管身份代次，不能用于新的成员或人员绑定。
func TestBookRecipient(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	delete(rows[0], "adminEpoch")
	delete(rows[0], "adminMemberId")
	raw, err := json.Marshal(rows)
	ensure(t, err)
	ensure(t, os.WriteFile(os.Getenv("PLAT_BOOK_APPROVAL_FILE"), raw, 0600))
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, "books", bookPayload(rows[0], "OLD"), 403)
	if n := len(f.call(t, "books", nil, 200)["openings"].([]any)); n != 2 {
		t.Fatal("已失效批准仍显示")
	}
}

// TestBookApprovalChanged 受任首管即使账号不变，成员或身份代次变化都需要重新审批。
func TestBookApprovalChanged(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	rows[0]["adminEpoch"] = 2
	rows[1]["adminMemberId"] = 2
	raw, err := json.Marshal(rows)
	ensure(t, err)
	ensure(t, os.WriteFile(os.Getenv("PLAT_BOOK_APPROVAL_FILE"), raw, 0600))
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, "books", bookPayload(rows[0], "OLD-EPOCH"), 403)
	f.call(t, "books", bookPayload(rows[1], "OLD-MEMBER"), 403)
	items, _ := f.call(t, "books", nil, 200)["openings"].([]any)
	if len(items) != 1 {
		t.Fatal("过期成员的核准项仍可用")
	}
}

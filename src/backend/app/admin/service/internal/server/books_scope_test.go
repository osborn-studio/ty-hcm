// 组织树有且只有一个权威根，子账套只能返回核准组织范围内的目录节点。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestBookTree 一个品牌不显示兄弟品牌的名称、编号或分页总数。
func TestBookTree(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	brand := f.call(t, "books", bookPayload(rows[0], "ONLY-A"), 200)
	checkSharedName(t, f)
	tkn := f.call(t, "books/select", object{"bookId": brand["id"]}, 200)
	f.token = tkn["access_token"].(string)
	path := "org-units?all=true"
	out := f.call(t, path, nil, 200)
	if out["total"] != "1" || out["rootCount"] != "1" {
		t.Fatal("品牌统计泄露其他节点")
	}
	row := out["items"].([]any)[0].(object)
	if row["name"] != "甲品牌改名" || row["id"] != float64(rows[0]["orgId"].(uint32)) {
		t.Fatal("没有共享组织编号或最新名称")
	}
	f.call(t, fmt.Sprintf("%s&orgUnitId=%d", path, rows[1]["orgId"]), nil, 404)
	f.call(t, "users?all=true", nil, 403)
	f.call(t, "roles?all=true", nil, 403)
}

// checkSharedName 全部受影响账套均获管理权，企业入口可对同一节点更名。
func checkSharedName(t *testing.T, f *fixture) {
	rows := f.call(t, "org-units?all=true", nil, 200)["items"].([]any)
	for _, raw := range rows {
		row := raw.(object)
		if row["code"] == "A" {
			f.putDirectory(t, fmt.Sprintf("org-units/%v", row["id"]), dirUpdate(row, "name", "甲品牌改名"), 200)
			return
		}
	}
	t.Fatal("缺少品牌甲")
}

// TestBookRoot 客户开通后禁止在原目录另建顶层组织，禁止改变核准根的身份。
func TestBookRoot(t *testing.T) {
	f := bookFixture(t)
	bookOrgSample(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	data := object{"name": "伪根", "code": "OUT", "status": "ON", "type": "COMPANY"}
	f.call(t, "org-units", object{"data": data, "requestKey": rand.Text()}, 409)
	root := memberEntry(t, f, "org-units", float64(1))
	f.putDirectory(t, "org-units/1", dirUpdate(root, "code", "NEW"), 409)
	f.putDirectory(t, "org-units/1", dirUpdate(root, "status", "OFF"), 409)
}

// TestBookParent 主核算组织移动到另一核算品牌下会产生重复归属，必须回滚。
func TestBookParent(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, "books", bookPayload(rows[0], "A"), 200)
	f.call(t, "books", bookPayload(rows[1], "B"), 200)
	row := memberEntry(t, f, "org-units", float64(2))
	f.putDirectory(t, "org-units/2", dirUpdate(row, "parentId", uint32(3)), 409)
	if memberEntry(t, f, "org-units", float64(2))["parentId"] != float64(1) {
		t.Fatal("冲突迁移未回滚")
	}
}

// TestBookLimited 其他账套没有管理资格时，不得以总账套的汇总权维护共享主数据。
func TestBookLimited(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, "books", bookPayload(rows[0], "A"), 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	db.HcmBook.Create().SetTenantID(1).SetCode("C").SetName("其他账套").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(ctx)
	f.call(t, "roles?all=true", nil, 403)
	f.call(t, "users?all=true", nil, 403)
	data := object{"name": "越权", "code": "OUT", "status": "ON", "type": "COMPANY", "parentId": 1}
	f.call(t, "org-units", object{"data": data, "requestKey": rand.Text()}, 403)
}

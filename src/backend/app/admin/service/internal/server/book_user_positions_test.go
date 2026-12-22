// 在选账装配中通过真实用户 HTTP 入口核实主兼岗、部分更新和并发版本。
package server_test

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// userPositions 两个现有品牌下各设置一个岗位。
func userPositions(t *testing.T, f *fixture) (object, object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	a := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	b := db.OrgUnit.Query().Where(orgunit.Code("B")).OnlyIDX(ctx)
	x := f.call(t, "positions", orgPosition(a), 200)
	other := object{"name": "接待", "code": "RECEPT", "orgUnitId": b, "type": "REGULAR", "status": "ON"}
	y := f.call(t, "positions", orgRequest(other), 200)
	// 开户时同时选择主岗、兼岗和账号备注。
	in := newAccountInput(t, f)
	data := object{"username": in["username"], "password": in["password"], "realname": "合成经办人", "description": "账号备注",
		"orgUnitIds": []uint32{a, b}, "positionIds": []any{x["id"], y["id"]}, "primaryPositionId": y["id"]}
	receipt := f.call(t, "users", orgRequest(data), 200)
	return receipt, data
}

// TestBookUserPositions 明确指定主岗，未改字段和过期窗口不会覆盖主岗。
func TestBookUserPositions(t *testing.T) {
	f := enterpriseFixture(t)
	initial, data := userPositions(t, f)
	user := memberEntry(t, f, "users", initial["id"])
	if user["primaryPositionId"] != data["primaryPositionId"] || user["description"] != data["description"] {
		t.Fatal("开户主岗和备注未回读")
	}
	path := fmt.Sprint("users/", initial["id"])
	first := data["positionIds"].([]any)[0]
	change := dirUpdate(user, "primaryPositionId", first)
	saved := f.putDirectory(t, path, change, 200)
	// 原申请重复提交只回读，原版本的另一请求拒绝。
	if f.putDirectory(t, path, change, 200)["version"] != saved["version"] {
		t.Fatal("主岗重试重复落库")
	}
	f.putDirectory(t, path, dirUpdate(user, "description", "过期备注"), 409)
	f.putDirectory(t, path, dirUpdate(saved, "description", ""), 200)
	verifyPositions(t, f, user, first)
}

// verifyPositions 确认列表与 Holo 物理主岗一致，账户配置不触及岗位编制。
func verifyPositions(t *testing.T, f *fixture, user object, first any) {
	t.Helper()
	row := memberEntry(t, f, "users", user["id"])
	if row["primaryPositionId"] != first || row["description"] != nil && row["description"] != "" || len(row["positionIds"].([]any)) != 2 {
		t.Fatal("清空备注修改了主兼岗")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	actual := f.db.Client.MembershipPosition.Query().Where(membershipposition.IsPrimary(true)).OnlyX(ctx)
	if float64(*actual.PositionID) != first || memberEntry(t, f, "positions", first)["headcount"] != float64(2) {
		t.Fatal("主岗与列表不一致或编制被改写")
	}
}

// TestBookUserLegacyFields 原整合模式既不修改主岗，也不新增备注权限。
func TestBookUserLegacyFields(t *testing.T) {
	f := workspaceFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	receipt := newDirectoryMember(t, f)
	path := fmt.Sprint("users/", receipt["id"])
	f.putDirectory(t, path, dirUpdate(receipt, "description", "原版"), 400)
	f.putDirectory(t, path, dirUpdate(receipt, "primaryPositionId", 1), 400)
}

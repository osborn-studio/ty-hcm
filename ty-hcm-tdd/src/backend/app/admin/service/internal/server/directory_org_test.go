// Holo 组织岗位的 Kratos 路由及真实 PostgreSQL 事务回归。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	// 在隔离模式测试平台的真实事务。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// orgHTTP 对每个用例使用独立模式和真实登录。
func orgHTTP(t *testing.T) *fixture {
	t.Helper()
	f := directoryFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	return f
}

// orgRequest 写入需要唯一的操作标识，防止重试重复建立记录。
func orgRequest(data object) object { return object{"data": data, "requestKey": rand.Text()} }

// orgCreate 当前企业可以创建多级组织。
func orgCreate(t *testing.T, f *fixture, code string, parent any) object {
	t.Helper()
	data := object{"name": "部门" + code, "type": "DEPARTMENT", "status": "ON", "code": code}
	if parent != nil {
		data["parentId"] = parent
	}
	return f.call(t, "org-units", orgRequest(data), 200)
}

// orgPut 生成独立 HTTP 请求，便于在多个连接中同时提交。
func orgPut(t *testing.T, f *fixture, path string, payload object) *http.Request {
	t.Helper()
	raw, err := json.Marshal(payload)
	ensure(t, err)
	req := httptest.NewRequest(http.MethodPut, "/admin/v1/"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	return req
}

// orgBranch 创建同企业内的组织和下级部门。
func orgBranch(t *testing.T, f *fixture) (object, object) {
	t.Helper()
	root := orgCreate(t, f, "HQ", nil)
	return root, orgCreate(t, f, "OPS", root["id"])
}

// TestDirectoryOrgTenant 两个企业使用同名部门、编码和岗位，查询与写入互不干扰。
func TestDirectoryOrgTenant(t *testing.T) {
	f := orgHTTP(t)
	_, dept := orgBranch(t, f)
	foreign := orgForeignFixture(t, f)
	rows := f.call(t, "org-units?page=2&pageSize=1", nil, 200)
	if rows["total"] != "2" || rows["rootCount"] != "1" || rows["items"].([]any)[0].(object)["id"] != dept["id"] {
		t.Fatalf("分页和根数未按企业过滤：%v", rows)
	}
	// 首先核对同名筛选，其次尝试引用其他企业编号。
	if f.call(t, "org-units?keyword=OPS", nil, 200)["total"] != "1" {
		t.Fatal("跨客户部门可见")
	}
	path := fmt.Sprintf("org-units/%d", foreign)
	f.putDirectory(t, path, dirUpdate(object{"version": "0"}, "name", "拒绝"), 404)
	f.call(t, "positions", orgPosition(foreign), 404)
	f.call(t, fmt.Sprintf("positions?orgUnitId=%d", foreign), nil, 404)
	f.call(t, "org-units?status=UNKNOWN", nil, 400)
}

// orgForeignFixture 在隔离测试模式中建立另一个独立客户的同名记录。
func orgForeignFixture(t *testing.T, f *fixture) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	c := f.db.Client
	other := c.Tenant.Create().SetCode("other").SetName("独立企业").SetStatus("ON").SetAuditStatus("APPROVED").SaveX(ctx)
	id := c.OrgUnit.Create().SetTenantID(other.ID).SetName("部门OPS").SetCode("OPS").SaveX(ctx).ID
	c.Position.Create().SetTenantID(other.ID).SetName("主管").SetCode("MGR").SetOrgUnitID(id).ExecX(ctx)
	return id
}

// orgPosition 使用 Holo 岗位字段创建管理岗位。
func orgPosition(id any) object {
	return orgRequest(object{"name": "主管", "code": "MGR", "orgUnitId": id, "type": "MANAGER", "status": "ON", "headcount": 2})
}

// orgOnlyEditor 只赋予目标目录的查看和维护权限，关联目录保持不可见。
func orgOnlyEditor(t *testing.T, f *fixture, kind string) *fixture {
	t.Helper()
	role, _, login := directoryReader(t, f)
	var ids []any
	for _, item := range f.call(t, "permissions?all=true", nil, 200)["items"].([]any) {
		perm := item.(object)
		if perm["code"] == "directory:"+kind+":read" || perm["code"] == "directory:"+kind+":write" {
			ids = append(ids, perm["id"])
		}
	}
	// 在独立登录会话上检验角色生效后的实际操作。
	path := fmt.Sprint("roles/", role["id"])
	f.putDirectory(t, path, dirUpdate(role, "permissionIds", ids), 200)
	editor := *f
	editor.token = editor.call(t, "login", login, 200)["access_token"].(string)
	return &editor
}

// TestDirectoryOrgLeaderPermission 只维护组织的账号可调整排序，不能改动负责人。
func TestDirectoryOrgLeaderPermission(t *testing.T) {
	f := orgHTTP(t)
	row := orgCreate(t, f, "QA", nil)
	editor := orgOnlyEditor(t, f, "org")
	path := fmt.Sprint("org-units/", row["id"])
	editor.putDirectory(t, path, dirUpdate(row, "leaderId", 0), 403)
	editor.putDirectory(t, path, dirUpdate(row, "sortOrder", 7), 200)
}

// TestDirectoryOrgPlacementPermission 仅维护岗位的用户调整编制时不会清空原部门。
func TestDirectoryOrgPlacementPermission(t *testing.T) {
	f := orgHTTP(t)
	root, dept := orgBranch(t, f)
	row := f.call(t, "positions", orgPosition(dept["id"]), 200)
	editor := orgOnlyEditor(t, f, "position")
	path := fmt.Sprint("positions/", row["id"])
	editor.putDirectory(t, path, dirUpdate(row, "orgUnitId", root["id"]), 403)
	editor.putDirectory(t, path, dirUpdate(row, "headcount", 7), 200)
	// 由获准查看部门的人重新打开岗位确认实际归属。
	saved := f.call(t, "positions", nil, 200)["items"].([]any)[0].(object)
	if saved["orgUnitId"] != dept["id"] || saved["headcount"] != float64(7) {
		t.Fatal("岗位归属或编制未按权限保存")
	}
}

// TestDirectoryOrgLifecycle 组织停用须处理下级和岗位引用，重复迁移不改变编号或清空关联。
func TestDirectoryOrgLifecycle(t *testing.T) {
	f := orgHTTP(t)
	root, dept := orgBranch(t, f)
	receipt := f.call(t, "positions", orgPosition(dept["id"]), 200)
	orgStop(t, f, root, 409)
	orgStop(t, f, dept, 409)
	// 重复结构准备与种子后，仍可使用原始登录会话和编号。
	ensure(t, f.db.Prepare(t.Context()))
	ensure(t, directory.SeedPermissions(viewer.NewSystemViewerContext(t.Context()), f.db.Client))
	orgPositionUpdate(t, f, receipt, root)
	orgStop(t, f, dept, 200)
	got := f.call(t, "org-units?status=OFF", nil, 200)
	if got["total"] != "1" || got["items"].([]any)[0].(object)["id"] != dept["id"] {
		t.Fatalf("停用回读错误：%v", got)
	}
	if f.call(t, "permissions?all=true", nil, 200)["total"] != "8" {
		t.Fatal("权限种子重复或丢失")
	}
}

// orgPositionUpdate 只改岗位编制后停用，验证未提交字段完整。
func orgPositionUpdate(t *testing.T, f *fixture, receipt, root object) {
	t.Helper()
	path := fmt.Sprint("positions/", receipt["id"])
	updated := f.putDirectory(t, path, dirUpdate(receipt, "headcount", 7), 200)
	q := fmt.Sprint("positions?orgUnitId=", root["id"])
	rows := f.call(t, q, nil, 200)
	row := rows["items"].([]any)[0].(object)
	if rows["total"] != "1" || row["headcount"] != float64(7) || row["name"] != "主管" || row["version"] != updated["version"] {
		t.Fatalf("岗位编制、归属或版本异常：%v", rows)
	}
	f.putDirectory(t, path, dirUpdate(updated, "status", "OFF"), 200)
}

// orgStop 停用组织时不自动删除任一引用。
func orgStop(t *testing.T, f *fixture, o object, status int) {
	t.Helper()
	path := fmt.Sprint("org-units/", o["id"])
	f.putDirectory(t, path, dirUpdate(o, "status", "OFF"), status)
}

// TestDirectoryOrgCycleAndMove 校验环、同级重名、重码和移动后实际持久化路径。
func TestDirectoryOrgCycleAndMove(t *testing.T) {
	f := orgHTTP(t)
	root, dept := orgBranch(t, f)
	leaf := orgCreate(t, f, "SUB", dept["id"])
	path := fmt.Sprint("org-units/", root["id"])
	f.putDirectory(t, path, dirUpdate(root, "parentId", leaf["id"]), 400)
	// 同级重名与跨层级同码都应冲突。
	orgDuplicate(t, f, root)
	target := orgCreate(t, f, "ZONE", root["id"])
	path = fmt.Sprint("org-units/", dept["id"])
	f.putDirectory(t, path, dirUpdate(dept, "parentId", target["id"]), 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	item := f.db.Client.OrgUnit.Query().Where(orgunit.Code("SUB")).OnlyX(ctx)
	want := fmt.Sprintf("/%v/%v/%v/", target["id"], dept["id"], leaf["id"])
	if item.Path == nil || *item.Path != want {
		t.Fatalf("未同步后代路径：%v", item.Path)
	}
}

// orgDuplicate 重复的写入不能改变树。
func orgDuplicate(t *testing.T, f *fixture, root object) {
	t.Helper()
	data := object{"type": "TEAM", "name": "部门OPS", "code": "DIFF", "parentId": root["id"], "status": "ON"}
	f.call(t, "org-units", orgRequest(data), 409)
	data["code"], data["name"] = "SUB", "另一组"
	f.call(t, "org-units", orgRequest(data), 409)
	if f.call(t, "org-units", nil, 200)["total"] != "3" {
		t.Fatal("拒绝写入后组织数量改变")
	}
}

// TestDirectoryOrgRace 相同版本的两个请求并发写入只允许一个成功。
func TestDirectoryOrgRace(t *testing.T) {
	f := orgHTTP(t)
	o := orgCreate(t, f, "RACE", nil)
	path := fmt.Sprint("org-units/", o["id"])
	start := make(chan struct{})
	requests := orgRace{f: f, path: path, version: o["version"], start: start}
	a, b := requests.ready(t, "甲"), requests.ready(t, "乙")
	close(start)
	// 期望一个成功，一个冲突，且只有一次更新审计。
	orgRaceCheck(t, f, <-a, <-b)
}

// orgRaceCheck 检查 HTTP 回执、变更次数及获胜请求的实际值。
func orgRaceCheck(t *testing.T, f *fixture, x, y int) {
	t.Helper()
	if min(x, y) != 200 || max(x, y) != 409 {
		t.Fatalf("并发响应：%d %d", x, y)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if f.db.Client.DirectoryChange.Query().CountX(ctx) != 2 {
		t.Fatal("并发审计有误")
	}
	name := f.call(t, "org-units", nil, 200)["items"].([]any)[0].(object)["name"]
	if x == 200 && name != "甲" || y == 200 && name != "乙" {
		t.Fatal("过期写入覆盖新值")
	}
}

// orgRace 保存共享的版本快照。
type orgRace struct {
	f       *fixture        // 已登录主账号
	path    string          // 目标组织地址
	version any             // 起始版本
	start   <-chan struct{} // 并发发令信号
}

// ready 在主协程完整生成请求，不跨协程调用测试断言。
func (r orgRace) ready(t *testing.T, name string) <-chan int {
	t.Helper()
	req := orgPut(t, r.f, r.path, dirUpdate(object{"version": r.version}, "name", name))
	code := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		<-r.start
		r.f.http.ServeHTTP(rec, req)
		code <- rec.Code
	}()
	return code
}

// TestDirectoryOrgAuditRollback 审计异常时组织和岗位均不得提交。
func TestDirectoryOrgAuditRollback(t *testing.T) {
	f := orgHTTP(t)
	root := orgCreate(t, f, "HQ", nil)
	// 故障只注入当前用例隔离模式的审计写入。
	f.db.Client.DirectoryChange.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, errors.New("模拟审计提交失败")
		})
	})
	path := fmt.Sprint("org-units/", root["id"])
	f.putDirectory(t, path, dirUpdate(root, "name", "未提交"), 503)
	f.call(t, "positions", orgPosition(root["id"]), 503)
	ctx := viewer.NewSystemViewerContext(t.Context())
	c := f.db.Client
	if c.OrgUnit.Query().Where(orgunit.Name("部门HQ")).CountX(ctx) != 1 || c.Position.Query().CountX(ctx) != 0 ||
		c.DirectoryChange.Query().CountX(ctx) != 1 {
		t.Fatal("审计失败后仍残留业务数据或审计")
	}
}

// TestDirectoryOrgDisabledRole 已停用角色不得新分配，失败不建立账号或成员。
func TestDirectoryOrgDisabledRole(t *testing.T) {
	f := orgHTTP(t)
	role, _, login := directoryReader(t, f)
	path := fmt.Sprint("roles/", role["id"])
	f.putDirectory(t, path, dirUpdate(role, "status", "OFF"), 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	c := f.db.Client
	before := c.User.Query().CountX(ctx)
	members := c.Membership.Query().CountX(ctx)
	// 合成测试密码仅在当前进程内使用。
	input := object{"username": "role_test", "realname": "停用验证", "password": login["password"], "status": "NORMAL", "roleIds": []any{role["id"]}}
	f.call(t, "users", orgRequest(input), 403)
	if c.User.Query().CountX(ctx) != before || c.Membership.Query().CountX(ctx) != members {
		t.Fatal("分配无效角色时残留了账号或成员记录")
	}
}

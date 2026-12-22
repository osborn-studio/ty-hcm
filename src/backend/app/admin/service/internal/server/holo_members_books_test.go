// 使用同一 PostgreSQL 模式的原账套授权和当前目录，核对历史、预约与新变更隔离。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 逐项回读业务分配及其实际范围。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/pkg/entgo/viewer"
)

// plannedMember 持有两份真实分配，供断言稳定编号与原范围使用。
type plannedMember struct {
	ctx       context.Context    // 测试隔离上下文
	db        *ent.Client        // 当前独立模式
	original  *ent.HcmAssignment // 原授权
	secondary int64              // 其他账套分配编号
	scope     int64              // 预约范围编号
}

// memberBooks 通过真实上限与分配仓储建立另一账套预约。
func memberBooks(t *testing.T, c *allocationCase, delay time.Duration) plannedMember {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := c.db.Client
	a := db.HcmAssignment.Query().Where(hcmassignment.RoleID(int64(c.roleID))).OnlyX(ctx)
	book := db.HcmBook.Create().SetTenantID(a.TenantID).SetCode("future").SetName("第二账套").
		SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(ctx)
	p := plannedMember{ctx: ctx, db: db, original: a}
	// 合成样本与现有账套通过企业、角色和成员主键关联。
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	p.secondary = p.schedule(t, tx, book.ID, delay)
	ensure(t, tx.Commit())
	p.scope = db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(p.secondary)).OnlyIDX(ctx)
	return p
}

// schedule 预约独立范围，不能把当前角色的有效期复制到未来账套。
func (p plannedMember) schedule(t *testing.T, tx *ent.Tx, book int64, delay time.Duration) int64 {
	t.Helper()
	a := p.original
	grant := tx.HcmGrant.Query().Where(hcmgrant.RoleID(a.RoleID)).OnlyX(p.ctx)
	now := time.Now().UTC()
	from, until := now.Add(delay), now.Add(3*time.Hour)
	place := scopelimit.Object{Kind: "STORE", Key: "S2", Source: "catalog-2"}
	limit := scopelimit.Input{TenantID: a.TenantID, BookID: book, RoleID: a.RoleID, Resource: grant.ResourceCode,
		Action: grant.ActionCode, MenuID: grant.MenuID, PermissionID: grant.PermissionID, At: now, Until: until, Reason: "第二账套上限", Objects: []scopelimit.Object{place}}
	gid, err := scopelimit.Apply(p.ctx, tx, limit)
	ensure(t, err)
	// 同一成员同一角色在另一账套中另有待生效的实际范围。
	scope := memberwrite.Scope{GrantID: gid, Kind: place.Kind, Key: place.Key, Source: place.Source, DateFrom: from, DateTo: until}
	in := memberwrite.Input{TenantID: a.TenantID, BookID: book, MembershipID: a.MembershipID, RoleID: a.RoleID,
		ActorID: a.AssignedBy, BindingID: *a.BindingID, Reason: "另一个账套预约", At: now, From: from, Until: until, Scopes: []memberwrite.Scope{scope}}
	id, err := memberwrite.Apply(p.ctx, tx, in)
	ensure(t, err)
	return id
}

// unchanged 通过原主键核对未撤销、未改写且唯一投影保留。
func (p plannedMember) unchanged(t *testing.T) {
	t.Helper()
	a := p.original
	rows := p.db.HcmAssignment.Query().Where(hcmassignment.IDIn(a.ID, p.secondary), hcmassignment.RevokedAtIsNil()).AllX(p.ctx)
	scope := p.db.HcmMemberScope.GetX(p.ctx, p.scope)
	if len(rows) != 2 || scope.AssignmentID != p.secondary || scope.ScopeKey != "S2" || scope.RevokedAt != nil || !scope.ValidFrom.After(time.Now()) {
		t.Fatal("分配或其他账套预约范围被用户列表覆盖")
	}
	// 账号仍然回读同一条成员角色投影。
	row := p.db.MembershipRole.Query().Where(membershiprole.MembershipID(uint32(a.MembershipID)), membershiprole.RoleID(uint32(a.RoleID))).OnlyX(p.ctx)
	if row.Status != membershiprole.StatusActive {
		t.Fatal("当前账套的有效投影失效")
	}
}

// TestHoloMembersAcrossBooks 用户切换后修改姓名及通用角色，不覆盖已有业务角色投影。
func TestHoloMembersAcrossBooks(t *testing.T) {
	c := newAllocationCase(t)
	a := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a"))
	c.save(t, a.id, choice("view", "a"))
	// 验证旧配置的预览不能在企业授权发生变化后继续确认。
	ticket := c.review(t, c.input(t, a.id, choice("view", "a")))
	p := memberBooks(t, c, 2*time.Hour)
	copy := *c.fixture
	f := workspaceFrom(t, &copy)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	checkMemberEdits(t, f, a.id, c.roleID)
	changeMemberPosition(t, f, a.id)
	// 原登录会话仍只能看到 A 的门店范围，B 的预约不应提前生效。
	a.expect(t, c.roleID, "view/a")
	p.unchanged(t)
	c.call(t, allocationChange, ticket, 409)
}

// checkMemberEdits 保留原角色可提交，跨账套投影不能从通用列表删除。
func checkMemberEdits(t *testing.T, f *fixture, uid, rid uint32) {
	t.Helper()
	path := fmt.Sprintf("users/%d", uid)
	usr := memberEntry(t, f, "users", float64(uid))
	old := memberEntry(t, f, "roles", float64(rid))
	if !memberPair(t, f, old, usr) {
		t.Fatal("初始投影未显示")
	}
	edited := f.putDirectory(t, path, dirUpdate(usr, "realname", "跨账套用户"), 200)
	data := object{"name": "补充角色", "code": "secondary", "status": "ON"}
	role := f.call(t, "roles", object{"requestKey": rand.Text(), "data": data}, 200)
	// 通用角色附加到原分配，不具备清空原分配的能力。
	grants := []any{old["id"], role["id"]}
	saved := f.putDirectory(t, path, dirUpdate(edited, "roleIds", grants), 200)
	f.putDirectory(t, path, dirUpdate(saved, "roleIds", grants[1:]), 409)
	if !memberPair(t, f, old, usr) || !memberPair(t, f, role, usr) {
		t.Fatal("原有分配与新增角色没有同时保留")
	}
}

// changeMemberPosition 确认带有两类角色的同一账号先关联岗位，再单独换岗。
func changeMemberPosition(t *testing.T, f *fixture, uid uint32) {
	t.Helper()
	_, dept := orgBranch(t, f)
	first := f.call(t, "positions", orgPosition(dept["id"]), 200)
	data := object{"name": "接待", "code": "RECEPTION", "orgUnitId": dept["id"], "type": "REGULAR", "status": "ON"}
	second := f.call(t, "positions", orgRequest(data), 200)
	before := memberEntry(t, f, "users", float64(uid))
	path := fmt.Sprintf("users/%d", uid)
	// 先设置所属部门和原岗位，再仅提交岗位掩码。
	bound := f.putDirectory(t, path, dirUpdate(before, "orgUnitIds", []any{dept["id"]}), 200)
	saved := f.putDirectory(t, path, dirUpdate(bound, "positionIds", []any{first["id"]}), 200)
	middle := memberEntry(t, f, "users", float64(uid))
	if !slices.Equal(middle["positionIds"].([]any), []any{first["id"]}) {
		t.Fatal("原岗未写入")
	}
	f.putDirectory(t, path, dirUpdate(saved, "positionIds", []any{second["id"]}), 200)
	assertMemberPosition(t, f, before, second)
}

// assertMemberPosition 通过用户、岗位及角色成员接口双向回读，核对授权角色没有随岗位消失。
func assertMemberPosition(t *testing.T, f *fixture, before, second object) {
	t.Helper()
	current := memberEntry(t, f, "users", before["id"])
	position := memberEntry(t, f, "positions", second["id"])
	if !slices.Equal(current["positionIds"].([]any), []any{position["id"]}) ||
		!slices.Equal(current["orgUnitIds"].([]any), []any{position["orgUnitId"]}) {
		t.Fatal("换岗后未保留正确部门和新岗")
	}
	// 一条 HR 账套角色和一条通用角色均应原样保留。
	grants := before["roleIds"].([]any)
	if len(grants) != 2 || !slices.Equal(grants, current["roleIds"].([]any)) || current["realname"] != before["realname"] {
		t.Fatal("单独换岗覆盖了角色关联或用户资料")
	}
	if !memberPair(t, f, object{"id": grants[0]}, current) || !memberPair(t, f, object{"id": grants[1]}, current) {
		t.Fatal("角色页未保留原成员")
	}
}

package scopeproof

import (
	"errors"
	"go-wind-admin/app/admin/service/internal/roles"
	"reflect"
	"testing"
)

// TestTeamSameProof 审批候选和本人访问使用同一时点、角色、直授及拒绝。
func TestTeamSameProof(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	f.key.BookID = f.book
	g := f.grant(f.role)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	member := f.teamMember()
	if len(member.Roles) != 1 || !reflect.DeepEqual(member.Rows, f.expect(1)) {
		t.Fatal("角色核验不一致", member)
	}
	f.direct(g, "ALLOW")
	if len(f.teamMember().Rows) != 2 {
		t.Fatal("漏掉独立的个人授权")
	}
	f.direct(g, "DENY")
	if len(f.teamMember().Rows) != 0 {
		t.Fatal("拒绝未参与审批核验")
	}
	checkTeamEpoch(t, f)
}

// teamMember 独立核对审批角色的实际绑定及成员。
func (f *fixture) teamMember() *Colleague {
	f.t.Helper()
	out, err := TeamAt(f.ctx, f.db, f.key)
	if err != nil {
		f.t.Fatal(err)
	}
	member := out.Members[f.key.MembershipID]
	if member == nil || member.BindingID != f.bind || member.UserID != f.key.UserID || member.Person == "" {
		f.t.Fatal("缺失候选人")
	}
	return member
}

// TestTeamDirectOnly 拥有办理权不自动成为角色节点的应办人。
func TestTeamDirectOnly(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	f.key.BookID = f.book
	g := f.grant(f.role)
	f.db.MembershipRole.Delete().ExecX(f.ctx)
	f.db.HcmAssignment.Delete().ExecX(f.ctx)
	d := f.direct(g, "ALLOW")
	if m := f.teamMember(); len(m.Roles) > 0 || len(m.Rows) != 1 {
		t.Fatal("直授生成了角色或丢失事项")
	}
	f.key.At = d.ValidUntil
	if len(f.teamMember().Rows) > 0 {
		t.Fatal("过期仍被指派")
	}
}

// checkTeamEpoch 旧会话不得沿用名单。
func checkTeamEpoch(t *testing.T, f *fixture) {
	t.Helper()
	f.key.Epoch++
	if _, err := TeamAt(f.ctx, f.db, f.key); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("旧会话仍可查询", err)
	}

}

// TestSystemTeam 后台读到的名单和授权与本人访问时一致，带登录身份或不是系统视图的一律拒绝。
func TestSystemTeam(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	f.key.BookID = f.book
	g := f.grant(f.role)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	want := f.teamMember()
	k := Key{TenantID: f.key.TenantID, BookID: f.key.BookID, At: f.key.At}
	out, err := SystemTeamAt(f.ctx, f.db, k)
	if err != nil || !reflect.DeepEqual(out.Members[f.key.MembershipID], want) {
		t.Fatal("后台核对与本人访问不一致", err)
	}
	// 账号、成员、当前选择任一项带了登录身份都不行。
	for _, bad := range []Key{f.key, {TenantID: k.TenantID, BookID: k.BookID, At: k.At, UserID: 1}, {TenantID: k.TenantID, BookID: k.BookID, At: k.At, MembershipID: 1}, {TenantID: k.TenantID, At: k.At}} {
		if _, err = SystemTeamAt(f.ctx, f.db, bad); !errors.Is(err, roles.ErrForbidden) {
			t.Fatal("带登录身份仍可按后台读取", err)
		}
	}
	if _, err = SystemTeamAt(t.Context(), f.db, k); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("不是系统视图仍可读取", err)
	}
	checkSystemTeamClosed(t, f, k)
}

// checkSystemTeamClosed 企业停用或账套停用后，后台也读不到名单。
func checkSystemTeamClosed(t *testing.T, f *fixture, k Key) {
	t.Helper()
	f.db.HcmBook.UpdateOneID(f.book).SetStatus("DISABLED").ExecX(f.ctx)
	if _, err := SystemTeamAt(f.ctx, f.db, k); err == nil {
		t.Fatal("账套停用后仍可读取")
	}
	f.db.HcmBook.UpdateOneID(f.book).SetStatus("ENABLED").ExecX(f.ctx)
	f.db.Tenant.UpdateOneID(k.TenantID).SetStatus("OFF").ExecX(f.ctx)
	if _, err := SystemTeamAt(f.ctx, f.db, k); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("企业停用后仍可读取", err)
	}
}

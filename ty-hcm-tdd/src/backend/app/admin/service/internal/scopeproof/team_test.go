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

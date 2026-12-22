// 用户编辑需要按真实目录、角色上限及其他账套的有效关系核对。
package allocation

import (
	"errors"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 使用真实交易记录核对跨账套影响。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestEditorRejectBatch 第二个角色越权或为受保护管理员时，第一项不能提前落库。
func TestEditorRejectBatch(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	in := f.inputs()
	// 同一事项已在目录核准，但第二角色不可超出西店上限。
	in[1].Choices[0].ObjectIds[0] = "east"
	f.reject(tx, in, roles.ErrInvalid)
	in = f.inputs()
	in[1].SourceVersion = "old"
	f.reject(tx, in, roles.ErrConflict)
	// 管理预设不能混作业务角色，且不能由未获转授权的账号代办。
	in = f.inputs()
	in[1].RoleId = tx.Role.Query().Where(role.Code("platform:admin")).OnlyIDX(f.ctx)
	f.reject(tx, in, roles.ErrNotFound)
	f.q.Actor.UserID += 99
	f.reject(tx, f.inputs(), roles.ErrForbidden)
}

// reject 拒绝的请求不产生部分命令、成员授权或对外影响。
func (f *editorFixture) reject(tx *ent.Tx, in []*api.AllocationInput, want error) {
	f.t.Helper()
	impacts, sum, err := ApplyEditor(f.ctx, tx, f.q, in)
	if !errors.Is(err, want) || len(impacts) != 0 || sum != "" {
		f.t.Fatalf("拒绝错误 %v，期望 %v", err, want)
	}
	if tx.HcmCommand.Query().Where(hcmcommand.RequestKey(in[0].RequestKey)).ExistX(f.ctx) {
		f.t.Fatal("被拒请求产生事件")
	}
	if tx.HcmAssignment.Query().Where(hcmassignment.RoleIDIn(int64(f.first), int64(f.second)),
		hcmassignment.BookID(f.q.Actor.BookID)).ExistX(f.ctx) {
		f.t.Fatal("被拒请求产生分配")
	}
}

// TestEditorSharedBooks 全企业管理人可调整当前账套，但不得误关闭另一账套有效分配。
func TestEditorSharedBooks(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	other := f.otherBook(tx)
	f.q.NewIdentity = false
	// 旧单账套入口不扩大成员可见范围。
	f.q.Actor.RequireShared = false
	f.reject(tx, f.inputs(), roles.ErrNotFound)
	f.q.Actor.RequireShared = true
	in := f.inputs()
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, in); err != nil {
		t.Fatal(err)
	}
	// 当前账套撤销，平台投影保留其他账套期限。
	f.q.At = f.q.At.Add(time.Second)
	in[0].Action, in[0].Until, in[0].Choices, in[0].RequestKey = "REVOKE", "", nil, "revoke"
	if _, _, err := ApplyEditor(f.ctx, tx, f.q, in[:1]); err != nil {
		t.Fatal(err)
	}
	f.checkOther(tx, other)
}

// otherBook 为同一企业成员在另一启用账套准备已生效授权。
func (f *editorFixture) otherBook(tx *ent.Tx) *ent.HcmAssignment {
	f.t.Helper()
	a := f.q.Actor
	other := tx.HcmBook.Create().SetTenantID(int64(a.TenantID)).SetCode("OTHER").SetName("另一账套").
		SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(f.ctx)
	member := tx.Membership.Query().Where(membership.UserID(f.q.UserID)).OnlyIDX(f.ctx)
	binding := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(f.q.UserID))).OnlyIDX(f.ctx)
	// 其他账套期限比当前账套更长。
	in := memberwrite.Input{TenantID: int64(a.TenantID), BookID: other.ID, RoleID: int64(f.first), MembershipID: int64(member),
		BindingID: binding, ActorID: int64(a.UserID), At: f.q.At, From: f.q.At, Until: f.q.At.Add(8 * time.Hour), Reason: "跨账套任职"}
	id, err := memberwrite.Apply(f.ctx, tx, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return tx.HcmAssignment.GetX(f.ctx, id)
}

// checkOther 同一平台唯一关联仍反映另一账套的已生效角色。
func (f *editorFixture) checkOther(tx *ent.Tx, other *ent.HcmAssignment) {
	f.t.Helper()
	row := tx.HcmAssignment.GetX(f.ctx, other.ID)
	if row.RevokedAt != nil || row.Version != other.Version {
		f.t.Fatal("另一账套被改写")
	}
	link := tx.MembershipRole.Query().Where(membershiprole.MembershipID(uint32(other.MembershipID)),
		membershiprole.RoleID(f.first)).OnlyX(f.ctx)
	if link.Status != membershiprole.StatusActive || link.EndAt == nil || !link.EndAt.Equal(other.ValidUntil) {
		f.t.Fatal("其他账套仍有效，平台关联应保留")
	}
}

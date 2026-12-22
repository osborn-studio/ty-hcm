// 验证修订号、时间边界与跨账套平台权限汇总。
package scopelimit

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// TestScopeRevision 同一事项每次写入开新段，前一段撤销且明示保留空上限。
func TestScopeRevision(t *testing.T) {
	f := setup(t)
	old := f.apply(f.in)
	change := f.in
	change.At = change.At.Add(time.Hour)
	change.Objects = nil
	empty := f.apply(change)
	prev := f.db.HcmGrant.GetX(f.ctx, old.ID)
	// 不能通过取消上限设置全局拒绝，也不能丢失版本。
	if prev.Version != 2 || prev.RevokedAt == nil || !prev.RevokedAt.Equal(change.At) || empty.RevisionNo != 2 || empty.RuleKey != old.RuleKey {
		t.Fatal("修订历史丢失")
	}
	if empty.MenuEnabled || string(empty.Ceiling) != "[]" {
		t.Fatal("空上限仍启用或未明确存储空集合")
	}
	f.projection(rolepermission.StatusOff)
	f.reopen(change)
}

// reopen 恢复本事项时复用唯一投影行。
func (f fixture) reopen(change Input) {
	t := f.t
	change.At = change.At.Add(time.Hour)
	change.Objects = f.in.Objects
	if f.apply(change).RevisionNo != 3 {
		t.Fatal("放宽未增加修订号")
	}
	f.projection(rolepermission.StatusOn)
}

// TestScopeOtherBook 另一账套仍有同一事项时不能关闭企业投影。
func TestScopeOtherBook(t *testing.T) {
	f := setup(t)
	f.apply(f.in)
	other := f.in
	other.BookID++
	row := f.apply(other)
	// 收回原账套，同角色在另一账套仍应可用。
	change := f.in
	change.At = change.At.Add(time.Hour)
	change.Objects = []Object{}
	f.apply(change)
	prev := f.db.HcmGrant.GetX(f.ctx, row.ID)
	if prev.Version != 1 || prev.RevokedAt != nil || prev.RevisionNo != 1 {
		t.Fatal("修改了另一账套的上限")
	}
	f.projection(rolepermission.StatusOn)
}

// TestScopePermissionMove 更换已核准权限编号时关闭孤立的旧投影。
func TestScopePermissionMove(t *testing.T) {
	f := setup(t)
	f.apply(f.in)
	change := f.in
	change.PermissionID++
	change.At = change.At.Add(time.Hour)
	f.apply(change)
	// 仅当前权限投影启用。
	p := f.db.RolePermission.Query().Where(rolepermission.StatusEQ(rolepermission.StatusOn)).OnlyX(f.ctx)
	if p.PermissionID == nil || int64(*p.PermissionID) != change.PermissionID {
		t.Fatal("旧目录权限仍启用")
	}
}

// TestScopeFirstEmpty 首次配置空集合不生成平台权限，业务修订可明确回读空数组。
func TestScopeFirstEmpty(t *testing.T) {
	f := setup(t)
	in := f.in
	in.Objects = nil
	g := f.apply(in)
	list, err := Decode(g)
	if err != nil || list == nil || len(list) != 0 || g.MenuEnabled {
		t.Fatal("未明确回读空集合", err)
	}
	if f.db.RolePermission.Query().ExistX(f.ctx) {
		t.Fatal("首次空上限却创建了平台权限")
	}
	// 开启上限只增加允许投影，不给成员补范围。
	in.Objects = f.in.Objects
	in.At = in.At.Add(time.Hour)
	g = f.apply(in)
	f.projection(rolepermission.StatusOn)
	if f.scopes(g.ID).ExistX(f.ctx) {
		t.Fatal("自动给成员补了范围")
	}
}

// TestScopeOtherTenant 同一个规则编号在其他企业始终从首个修订开始。
func TestScopeOtherTenant(t *testing.T) {
	f := setup(t)
	in := f.in
	in.Objects = nil
	old := f.apply(in)
	// 合成相同逻辑键，核对企业谓词与账套谓词独立存在。
	in.TenantID++
	other := f.apply(in)
	if other.RevisionNo != 1 || f.db.HcmGrant.GetX(f.ctx, old.ID).RevokedAt != nil {
		t.Fatal("跨企业修订了角色")
	}
}

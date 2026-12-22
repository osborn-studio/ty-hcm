// 多账套多动作修订必须在同一事务中按原授权迁移。
package scopelimit

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
)

// batch 办理同一角色的整份业务模板。
func (f fixture) batch(items ...Input) {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	if err = ApplyBatch(f.ctx, tx, items); err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
}

// TestTemplateBatchCarry 西店收窄保留原预约，再次放宽不补东店权限。
func TestTemplateBatchCarry(t *testing.T) {
	f := setup(t)
	old := f.apply(f.in)
	a := f.assignment(20)
	kept := f.scope(old, a, f.in.Objects[1], f.in.At.Add(2*time.Hour))
	lost := f.scope(old, a, f.in.Objects[0], f.in.At)
	// 同一资源的不同动作和另一账套均独立。
	next := f.in
	next.At, next.Until, next.Objects = next.At.Add(time.Hour), next.At.Add(5*time.Hour), next.Objects[1:]
	edit, other := next, next
	edit.Action, edit.PermissionID, edit.MenuID = "edit", 41, 51
	other.BookID = 9
	f.batch(next, edit, other)
	current := f.latest()
	f.copied(kept, current)
	f.closed(lost, next.At)
	f.checkWider(current, edit, other)
}

// latest 回读原账套查看权限的最后一版。
func (f fixture) latest() *ent.HcmGrant {
	return f.db.HcmGrant.Query().Where(hcmgrant.BookID(f.in.BookID), hcmgrant.ActionCode(f.in.Action)).
		Order(ent.Desc(hcmgrant.FieldRevisionNo)).FirstX(f.ctx)
}

// checkWider 放宽上限后仍保留原个人限制。
func (f fixture) checkWider(current *ent.HcmGrant, edit, other Input) {
	f.t.Helper()
	next := f.in
	next.At = current.ValidFrom.Add(time.Hour)
	edit.At, edit.Objects = next.At, nil
	f.batch(next, edit)
	if got := f.scopes(f.latest().ID).OnlyX(f.ctx); !got.ValidUntil.Equal(current.ValidUntil) || got.ScopeKey != "西店" {
		f.t.Fatal("批处理扩大了个人授权")
	}
	// 清除原账套上限，第二本仍授权查看。
	next.At, next.Objects = next.At.Add(time.Hour), nil
	f.batch(next)
	f.checkProjection(other.PermissionID, rolepermission.StatusOn)
	f.checkProjection(edit.PermissionID, rolepermission.StatusOff)
}

// checkProjection 企业投影在全部账套内按稳定权限核查。
func (f fixture) checkProjection(id int64, want rolepermission.Status) {
	f.t.Helper()
	row := f.db.RolePermission.Query().Where(rolepermission.PermissionID(uint32(id))).OnlyX(f.ctx)
	if row.Status == nil || *row.Status != want {
		f.t.Fatal("批量投影错误")
	}
}

// TestTemplateBatchValidation 同一动作重复或跨角色时应在首笔写入前整单拒绝。
func TestTemplateBatchValidation(t *testing.T) {
	f := setup(t)
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 禁止重复或跨角色。
	if !errors.Is(ApplyBatch(f.ctx, tx, []Input{f.in, f.in}), roles.ErrInvalid) {
		t.Fatal("同一事项重复受理")
	}
	other := f.in
	other.RoleID++
	if !errors.Is(ApplyBatch(f.ctx, tx, []Input{f.in, other}), roles.ErrInvalid) || tx.HcmGrant.Query().ExistX(f.ctx) {
		t.Fatal("越界申请部分生效")
	}
}

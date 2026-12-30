// 入职单上的旧可写清单不应覆盖其他公司已生效的共用资料。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"time"
)

// liveEntryForm 本人保存和经办代录都以锁内的实际工作为准，旧授权只能收窄。
func liveEntryForm(ctx context.Context, tx *ent.Tx, k reviewDocket, at time.Time) (EntryForm, error) {
	form, err := decodeForm(k.row)
	if err != nil {
		return EntryForm{}, err
	}
	// 经办和本人解封当前值始终使用判定在职范围的同一个时刻。
	form.profileAt = at
	root, err := k.profileRoot(ctx, tx)
	if err != nil || root == 0 {
		return form, err
	}
	now := ProfileWorkQuery{Tenant: k.row.TenantID, Person: root, At: at}
	return k.reconcileForm(ctx, tx, form, now)
}

// reconcileForm 以主库当前有效工作决定重采或重认。
func (k reviewDocket) reconcileForm(ctx context.Context, tx *ent.Tx, form EntryForm, now ProfileWorkQuery) (EntryForm, error) {
	uses, err := LockProfileWorks(ctx, tx, now)
	if err != nil {
		return EntryForm{}, err
	}
	// 历史稿可能先于首次上传就已跨过工作截止日。
	if err = k.bindLegacyShare(ctx, tx, &form, now.At); err != nil {
		return EntryForm{}, err
	}
	if len(uses) == 0 {
		// 本人入口由 StartRetake 同事务撤用旧件并提升账号代次，代录才由经办重开可填项。
		if form.Mode == "PROXY" {
			err = k.endShared(ctx, tx, &form, now.At)
		}
		return form, err
	}
	// 先收回实际在用资料的改写资格，核准现值发生变化再准备本人重认。
	form.shared = true
	form.Allowed = slices.DeleteFunc(form.Allowed, sharedField)
	if err = k.recheckShared(ctx, tx, &form, now); err != nil {
		return EntryForm{}, err
	}
	return form, nil
}

// profileRoot 已关联档案按该根核实，预登记按核准主体及当前已核别名回读。
func (k reviewDocket) profileRoot(ctx context.Context, tx *ent.Tx) (int64, error) {
	d := k.row
	if d.PersonID != nil {
		return *d.PersonID, nil
	}
	p, err := tx.HcmPerPerson.Query().Where(person.TenantID(d.TenantID), person.PersonKey(d.SubjectKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	// 已核别名参与同一根的所有工作。
	if p.CanonicalID != nil {
		return *p.CanonicalID, nil
	}
	return p.ID, nil
}

// sharedField 缺的照片可按本单核准项补交，四类共用值必须通过员工资料办理。
func sharedField(key string) bool {
	switch key {
	case "name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number":
		return true
	default:
		return false
	}
}

// restrictProxy 核验和退回后也不能用旧经办权限清单绕过本人资料只读限制。
func (q *EntryReviewCommand) restrictProxy(form EntryForm) error {
	if form.Target != q.Target {
		return roles.ErrConflict
	}
	if !form.shared {
		return nil
	}
	for key := range q.Values {
		if sharedField(key) {
			return roles.ErrForbidden
		}
	}
	q.Permitted = slices.DeleteFunc(slices.Clone(q.Permitted), sharedField)
	return nil
}

// EntryProfileRoot 已锁原单按正式人员或预登记主体返回当前档案根。
func EntryProfileRoot(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (int64, error) {
	if tx == nil || row == nil || row.Kind != "ENTRY" {
		return 0, roles.ErrInvalid
	}
	return (reviewDocket{row: row}).profileRoot(ctx, tx)
}

// EntryFormForDocket 已由办理命令持锁时直接复用原单读取，不再次取锁或反查本人会话。
func EntryFormForDocket(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, at time.Time) (EntryForm, error) {
	if tx == nil || row == nil || row.Kind != "ENTRY" || at.IsZero() {
		return EntryForm{}, roles.ErrInvalid
	}
	return liveEntryForm(ctx, tx, reviewDocket{row: row}, at)
}

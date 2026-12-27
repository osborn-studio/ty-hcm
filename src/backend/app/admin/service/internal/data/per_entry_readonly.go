// 入职单上的旧可写清单不应覆盖其他公司已生效的共用资料。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"time"
)

// liveEntryForm 本人保存和经办代录都以锁内的实际工作为准，旧授权只能收窄。
func liveEntryForm(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, at time.Time) (EntryForm, error) {
	form, err := decodeForm(row)
	if err != nil {
		return EntryForm{}, err
	}
	shared, err := entryShared(ctx, tx, row, at)
	if err != nil {
		return EntryForm{}, err
	}
	if shared {
		form.shared = true
		form.Allowed = slices.DeleteFunc(form.Allowed, sharedField)
	}
	return form, nil
}

// entryShared 已关联正式档案时按该根的全部工作复验，预登记仍按经核实的主体及已核别名复验。
func entryShared(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, at time.Time) (bool, error) {
	if row.PersonID == nil {
		return (entryEmployment{tenant: row.TenantID, key: row.SubjectKey, at: at}).employed(ctx, tx)
	}
	uses, err := LockProfileWorks(ctx, tx, ProfileWorkQuery{Tenant: row.TenantID, Person: *row.PersonID, At: at})
	return len(uses) > 0, err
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

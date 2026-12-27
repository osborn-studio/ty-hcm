// 资料用途与实际在职窗口逐一核实，禁止把页面可见的部分工作当作完整集合。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/roles"
)

// VerifyUses 由办理事务在企业锁内重算。清理期限由受控留存策略另核。
func (a ProfileAdoption) VerifyUses(ctx context.Context, tx *ent.Tx, subject string) ([]int64, error) {
	if !a.valid() || tx == nil || subject == "" {
		return nil, roles.ErrInvalid
	}
	uses, err := LockProfileWorks(ctx, tx, ProfileWorkQuery{Tenant: a.Tenant, Person: a.Person, At: a.At})
	if err != nil {
		return nil, err
	}
	if err = a.available(ctx, tx, subject); err != nil {
		return nil, err
	}
	if len(uses) != len(a.Uses) {
		return nil, roles.ErrConflict
	}
	frozen := make(map[int64]ProfileUse, len(a.Uses))
	for _, u := range a.Uses {
		frozen[u.Work] = u
	}
	ids := make([]int64, 0, len(uses))
	for _, u := range uses {
		v := frozen[u.Work]
		if u.Book != v.Book || u.Company != v.Company || !sameProfileEnd(u.Until, v.Until) {
			return nil, roles.ErrConflict
		}
		ids = append(ids, u.Work)
	}
	return ids, nil
}

// sameProfileEnd 跨时区按实际截止瞬间比较，不能把无截止视为零时。
func sameProfileEnd(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// available 受影响的别名也不能有已送审入职，否则先撤回或退回。
func (a ProfileAdoption) available(ctx context.Context, tx *ent.Tx, subject string) error {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(a.Tenant), p.Or(p.ID(a.Person), p.CanonicalID(a.Person))).Select(p.FieldID, p.FieldPersonKey).All(ctx)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.ID == a.Person && row.PersonKey != subject {
			return roles.ErrConflict
		}
		keys = append(keys, row.PersonKey)
	}
	sent, err := tx.HcmPerDocket.Query().Where(d.TenantID(a.Tenant), d.Kind("ENTRY"), d.SubjectKeyIn(keys...),
		d.StageIn("APPROVING", "APPROVED", "PENDING_ARRIVAL", "BLOCKED")).Exist(ctx)
	if err == nil && sent {
		return roles.ErrConflict
	}
	return err
}

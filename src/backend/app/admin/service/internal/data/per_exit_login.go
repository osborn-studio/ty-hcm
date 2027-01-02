// 最后一份工作截止后要结束哪些登录。合并过的档案按同一个人判断，账号绑在哪份档案上都一样。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// EndedLogins 本人已没有在职工作时返回现在绑定的本企业账号，仍有在职工作时返回空。
// 这里的档案是离职工作所属的那份，可以已经并入他人。
func EndedLogins(ctx context.Context, tx *ent.Tx, q ProfileWorkQuery) ([]int64, error) {
	person, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.ID(q.Person)).Only(ctx)
	if err != nil {
		return nil, err
	}
	// 在职与否按保留的档案重算，不看这份工作原来挂在谁名下。
	q.Person = rootOf(person)
	works, err := LockProfileWorks(ctx, tx, q)
	if err != nil || len(works) > 0 {
		return nil, err
	}
	keys, err := profileKeys(ctx, tx, q.Tenant, []int64{q.Person})
	if err != nil {
		return nil, err
	}
	return boundUsers(ctx, tx, q.Tenant, keys)
}

// boundUsers 只取本企业账号，与锁账号时的范围一致，不影响同一人在别家企业的登录。
func boundUsers(ctx context.Context, tx *ent.Tx, tenant int64, keys []string) ([]int64, error) {
	rows, err := tx.HcmPersonBinding.Query().Where(b.PersonKeyIn(keys...), b.EndedAtIsNil()).Order(ent.Asc(b.FieldID)).Select(b.FieldUserID).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ids := make([]uint32, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, uint32(row.UserID))
	}
	// 绑定本身不带企业，按账号归属再筛一次。
	own, err := tx.User.Query().Where(user.TenantID(uint32(tenant)), user.IDIn(ids...)).Order(ent.Asc(user.FieldID)).IDs(ctx)
	out := make([]int64, 0, len(own))
	for _, id := range own {
		out = append(out, int64(id))
	}
	return out, err
}

// rootOf 并入他人的档案按保留档案算，其余就是自己。合并只有一层。
func rootOf(person *ent.HcmPerPerson) int64 {
	if person.CanonicalID != nil {
		return *person.CanonicalID
	}
	return person.ID
}

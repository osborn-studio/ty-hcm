// 同一自然人可能使用多个账号，通用角色也不能成为本人绕过授权的方式。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// independentMember 仅校验新授关系。无员工档案的普通账号仍可独立取得通用分工。
func (e *userEdit) independentMember(ctx context.Context, db *ent.Client) error {
	if !e.bookUser() {
		return nil
	}
	cat, err := scopecatalog.Load(e.TenantID, e.BookID)
	if err != nil {
		return ErrForbidden
	}
	rows, err := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDIn(int64(e.ActorID), int64(e.current.Id)),
		hcmpersonbinding.BoundAtLTE(e.at), hcmpersonbinding.Or(hcmpersonbinding.EndedAtIsNil(), hcmpersonbinding.EndedAtGT(e.at))).All(ctx)
	if err != nil {
		return err
	}
	// 已核准的登记与本人绑定不能互相矛盾。
	return independentKeys(e.ActorID, e.current.Id, cat, rows)
}

// independentKeys 绑定、初始管理人登记都按自然人稳定键核对。
func independentKeys(actor, user uint32, cat scopecatalog.Catalog, rows []*ent.HcmPersonBinding) error {
	keys := map[uint32]string{actor: cat.ManagerKey(actor), user: cat.ManagerKey(user)}
	seen := map[uint32]bool{}
	for _, row := range rows {
		id := uint32(row.UserID)
		if seen[id] || row.PersonKey == "" || keys[id] != "" && keys[id] != row.PersonKey {
			return ErrForbidden
		}
		seen[id], keys[id] = true, row.PersonKey
	}
	if actor == user || keys[actor] != "" && keys[actor] == keys[user] {
		return ErrForbidden
	}
	return nil
}

// 规则办理在企业锁内沿已核准人员关系复验，既不依赖姓名也不信任请求自报的自然人。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// principals 原始绑定和旧账号保留不改。核对动作同时验证当时的账号和现在的自然人。
func (x *policyDesk) principals(action string) error {
	ids := []int64{x.Binding}
	if action == per.ConfigConfirm {
		ids = append(ids, *x.next.MakerBindingID)
	}
	people, err := x.tx.HcmPersonBinding.Query().Where(b.IDIn(ids...)).Order(ent.Asc(b.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if len(people) != len(ids) || len(people) == 2 && people[0].UserID == people[1].UserID {
		return roles.ErrForbidden
	}
	// 同一人改绑、合并后均须回避。
	return x.distinctPeople(people)
}

// distinctPeople 在一份企业快照中只读实际归并链和目标，循环中不访问数据库。
func (x *policyDesk) distinctPeople(people []*ent.HcmPersonBinding) error {
	aliases, err := PersonnelAliases(x.ctx, x.tx, x.Tenant)
	if err != nil {
		return err
	}
	return x.identities(people, aliases)
}

// identities 由绑定原号区分两位当事人，不依赖数据库返回顺序。
func (x *policyDesk) identities(people []*ent.HcmPersonBinding, aliases map[string]string) error {
	for _, v := range people {
		key := PolicyPerson(v.PersonKey, aliases)
		if key == "" {
			return roles.ErrForbidden
		}
		// 核对前同时保留两个归并后的键。
		if v.ID == x.Binding {
			x.actor = key
		} else {
			x.maker = key
		}
	}
	if x.actor == x.maker {
		return roles.ErrForbidden
	}
	return nil
}

// PersonnelAliases 企业内一次装载已归并档案和目标，供审批、派发和策略共用。
func PersonnelAliases(ctx context.Context, tx *ent.Tx, tenant int64) (map[string]string, error) {
	merged, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.Or(p.State("MERGED"), p.CanonicalIDNotNil())).
		Select(p.FieldID, p.FieldPersonKey, p.FieldCanonicalID, p.FieldState).All(ctx)
	if err != nil || len(merged) == 0 {
		return nil, err
	}
	// 只补载保留档，链中间的归并档已在第一批。
	ids := make([]int64, 0, len(merged))
	for _, row := range merged {
		if row.CanonicalID != nil {
			ids = append(ids, *row.CanonicalID)
		}
	}
	roots, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.IDIn(ids...), p.StateNEQ("MERGED"), p.CanonicalIDIsNil()).
		Select(p.FieldID, p.FieldPersonKey, p.FieldState).All(ctx)
	if err != nil {
		return nil, err
	}
	return AliasMap(append(merged, roots...))
}

// AliasMap 复用锁内人员快照，未生效、缺目标或归并成环均不能作为同人依据。
func AliasMap(rows []*ent.HcmPerPerson) (map[string]string, error) {
	keys := make(map[int64]string, len(rows))
	for _, row := range rows {
		keys[row.ID] = row.PersonKey
	}
	aliases := map[string]string{}
	// 有归并状态却没有目标时不允许退回旧号。
	for _, row := range rows {
		if row.CanonicalID == nil && row.State != "MERGED" {
			continue
		}
		if row.CanonicalID == nil || row.State != "MERGED" || keys[*row.CanonicalID] == "" {
			return nil, roles.ErrConflict
		}
		aliases[row.PersonKey] = keys[*row.CanonicalID]
	}
	// 循环归并没有可核实的最终身份，所有消费入口统一拒绝。
	for key := range aliases {
		if PolicyPerson(key, aliases) == "" {
			return nil, roles.ErrConflict
		}
	}
	return aliases, nil
}

// PolicyPerson 链中断或成环时没有可核实的自然人。
func PolicyPerson(key string, aliases map[string]string) string {
	for steps := 0; steps <= len(aliases); steps++ {
		next, ok := aliases[key]
		if !ok {
			return key
		}
		key = next
	}
	return ""
}

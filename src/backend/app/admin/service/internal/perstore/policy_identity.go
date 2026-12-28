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
	aliases, err := personnelAliases(x.ctx, x.tx, x.Tenant)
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

// PolicyAliases 为锁内政策查看复用配置命令核准自然人的同一份归并关系。
func PolicyAliases(ctx context.Context, tx *ent.Tx, tenant int64) (map[string]string, error) {
	return personnelAliases(ctx, tx, tenant)
}

// personnelAliases 配置和镜像按相同的企业归并事实核实自然人。
func personnelAliases(ctx context.Context, tx *ent.Tx, tenant int64) (map[string]string, error) {
	merged, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.Or(p.State("MERGED"), p.CanonicalIDNotNil())).
		Select(p.FieldPersonKey, p.FieldCanonicalID, p.FieldState).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(merged) == 0 {
		return nil, nil
	}
	// 缺少保留人编号的归并不可用，禁止退回到旧自然人键。
	ids := make([]int64, 0, len(merged))
	for _, v := range merged {
		if v.State != "MERGED" || v.CanonicalID == nil {
			return nil, roles.ErrConflict
		}
		ids = append(ids, *v.CanonicalID)
	}
	// 目标人员不必是平台账号。
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant), p.IDIn(ids...)).Select(p.FieldID, p.FieldPersonKey).All(ctx)
	if err != nil {
		return nil, err
	}
	return policyNames(merged, rows), nil
}

// policyNames 目标不在同企业时保留空键，由自然人核验拒绝。
func policyNames(merged, rows []*ent.HcmPerPerson) map[string]string {
	names := map[int64]string{}
	for _, v := range rows {
		names[v.ID] = v.PersonKey
	}
	out := map[string]string{}
	for _, v := range merged {
		out[v.PersonKey] = names[*v.CanonicalID]
	}
	return out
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

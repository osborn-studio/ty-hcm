// 在企业核准目录内缩小个人授权和可选对象，覆盖所有上级的生效边界。
package orgscope

import (
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// earlier 截止时间取非空的较早时刻。
func earlier(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// category 公司类沿用原公司授权类别，档口没有对应的授权类别，不能推测。
func category(kind string) string {
	switch kind {
	case "GROUP", "STORE", "DEPARTMENT":
		return kind
	case "SINGLE", "BRAND", "COMPANY":
		return "COMPANY"
	default:
		return ""
	}
}

// access 仅接受十进制平台稳定键，拒绝按别名、编码或门店名称反查。
func (v *View) access(book int64, kind, key string) (string, period, bool) {
	num, err := strconv.ParseUint(key, 10, 32)
	n := v.current[uint32(num)]
	if err != nil || num == 0 || key != strconv.FormatUint(num, 10) || kind == "" || category(n.Kind) != kind {
		return "", period{}, false
	}
	path, err := orgperiod.Path(v.current, n.ID)
	if err != nil {
		return "", period{}, false
	}
	// 至少有一条本账套实际映射覆盖完整路径。
	span, ok := v.branch(path)
	if !ok {
		return "", period{}, false
	}
	end, covered := v.coverage(book, path)
	span.next = earlier(span.next, end)
	return n.Name, span, covered
}

// coverage 本账套存在多条有效映射时，取实际覆盖该对象的最后期限。
func (v *View) coverage(book int64, path []uint32) (time.Time, bool) {
	var end time.Time
	for _, link := range v.mappings[book] {
		id := uint32(link.OrgID)
		if int64(id) != link.OrgID || id != path[len(path)-1] && (!link.IncludeChildren || !slices.Contains(path, id)) {
			continue
		}
		// 任一有效的长期映射都没有预设截止时刻。
		if link.ValidUntil == nil {
			return time.Time{}, true
		}
		if link.ValidUntil.After(end) {
			end = *link.ValidUntil
		}
	}
	return end, !end.IsZero()
}

// branch 任一祖先待投影或停用都不能沿用旧门店范围。
func (v *View) branch(path []uint32) (period, bool) {
	var span period
	for _, id := range path {
		n := v.current[id]
		if n.Status != "ON" || !v.published[n.Version] {
			return period{}, false
		}
		// 上级改隶同样收回原子树的授权，移回原路径也不能恢复。
		p := v.boundaries[id]
		if p.changed.After(span.changed) {
			span.changed = p.changed
		}
		span.next = earlier(span.next, p.next)
	}
	return span, true
}

// Until 角色上限换版时可能复制个人范围，故原分配与个人范围都必须在新归属下签发。
func (v *View) Until(sc *ent.HcmMemberScope, assigned, end time.Time) (time.Time, bool) {
	if sc == nil {
		return time.Time{}, false
	}
	if sc.ScopeKind == "PERSON" {
		return v.personUntil(sc, assigned, end)
	}
	// 其他历史对象继续沿用原目录约束。
	if v == nil || v.current == nil || sc.ScopeKind == "SELF" || sc.ScopeKind == "PAY_GROUP" {
		return end, true
	}
	if sc.TenantID != v.tenant {
		return time.Time{}, false
	}
	_, p, ok := v.access(sc.BookID, sc.ScopeKind, sc.ScopeKey)
	if !ok || sc.CreatedAt.Before(p.changed) || assigned.Before(p.changed) {
		return time.Time{}, false
	}
	// 变更生效后才起始的预约分配没有任何可用时段。
	end = earlier(end, p.next)
	return end, sc.ValidFrom.Before(end)
}

// Catalog 仅替换已核准对象的显示名和可选性，不补发新组织、不改对象编号及工资组。
func (v *View) Catalog(cat scopecatalog.Catalog) scopecatalog.Catalog {
	book, err := strconv.ParseInt(cat.BookID, 10, 64)
	if v != nil && (err != nil || int64(cat.TenantID) != v.tenant) {
		return scopecatalog.Catalog{}
	}
	cat.Items = slices.Clone(cat.Items)
	for i, item := range cat.Items {
		cat.Items[i].Objects = v.candidates(book, item.Objects)
	}
	return cat
}

// CompanyKeys 只为已过滤到当前账套的公司叶子还原正式业务编码，重名时不能任选其一。
func (v *View) CompanyKeys(catalog scopecatalog.Catalog) map[string]string {
	if v == nil || v.current == nil {
		return nil
	}
	keys := map[string]string{}
	for _, item := range catalog.Items {
		for _, o := range item.Objects {
			if o.Kind != "COMPANY" {
				continue
			}
			v.addCompany(keys, o.Key)
		}
	}
	return keys
}

// addCompany 品牌组织即使使用公司类授权也不是独立雇主，重名一律保留空的不可用键。
func (v *View) addCompany(keys map[string]string, key string) {
	id, err := strconv.ParseUint(key, 10, 32)
	n := v.current[uint32(id)]
	if err != nil || n.Status != "ON" || n.Kind != "COMPANY" && n.Kind != "SINGLE" || n.Code == "" {
		return
	}
	if prev, ok := keys[n.Code]; ok && prev != key {
		keys[n.Code] = ""
		return
	}
	keys[n.Code] = key
}

// candidates 本人、工资组仍由原有独立来源核实，其他对象仅展示企业组织的当前名称。
func (v *View) candidates(book int64, source []scopecatalog.Object) []scopecatalog.Object {
	objects := make([]scopecatalog.Object, 0, len(source))
	for _, o := range source {
		if o.Kind == "PERSON" {
			if _, ok := v.person(book, o); ok {
				objects = append(objects, o)
			}
		} else if v == nil || v.current == nil || o.Kind == "SELF" || o.Kind == "PAY_GROUP" {
			objects = append(objects, o)
		} else if name, _, ok := v.access(book, o.Kind, o.Key); ok {
			o.Name = name
			objects = append(objects, o)
		}
	}
	return objects
}

// RequiresPeriod 仅真实组织历史或指定人员存在可用于收紧有效期的归属日历。
func (v *View) RequiresPeriod(kind string) bool {
	return kind == "PERSON" || v != nil && v.current != nil && kind != "SELF" && kind != "PAY_GROUP"
}

// End 在写入前对同一个核准对象核对最早截止，不能预约从改隶后才生效的旧授权。
func (v *View) End(bookID string, obj scopecatalog.Object, until time.Time) (time.Time, bool) {
	if !v.RequiresPeriod(obj.Kind) {
		return until, true
	}
	book, err := strconv.ParseInt(bookID, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	// 指定人员只核对相应对象和身份期限，不复用组织编号。
	if obj.Kind == "PERSON" {
		p, ok := v.person(book, obj)
		return earlier(until, p.next), ok
	}
	_, p, ok := v.access(book, obj.Kind, obj.Key)
	return earlier(until, p.next), ok
}

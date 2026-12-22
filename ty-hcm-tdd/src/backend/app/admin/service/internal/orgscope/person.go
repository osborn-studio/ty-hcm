// 指定人员由服务端受控目录和真实人员绑定共同定位，不使用显示名或组织主键推测。
package orgscope

import (
	"context"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// personTarget 固定对象编号及附带条件，禁止跨账套复用。
type personTarget struct {
	book   int64               // 账套编号
	object scopecatalog.Object // 受控目录中的完整对象
}

// personSource 成员范围按核准目录版本、稳定人员键与工资组核对。
type personSource struct {
	book    int64  // 账套编号
	version string // 目录版本
	key     string // 核准的人员键
	group   string // 原有工资组约束
}

// personIndex 候选和既有范围来自同一批绑定查询。
type personIndex struct {
	objects map[personTarget]period // 可选对象
	keys    map[personSource]period // 已授范围
}

// loadPeople 不含指定人员的企业跳过绑定查询。
func (v *View) loadPeople(ctx context.Context, db *ent.Client, q Query) error {
	catalogs, err := scopecatalog.LoadMany(q.TenantID, q.Books)
	if err != nil {
		return err
	}
	targets, keys := approvedPeople(catalogs)
	if len(keys) == 0 {
		return nil
	}
	active, err := q.boundPeople(ctx, db, slices.Collect(maps.Keys(keys)))
	if err != nil {
		return err
	}
	// 只有当前账套受控来源与本企业有效绑定的交集可以被选中。
	v.people = personIndex{objects: map[personTarget]period{}, keys: map[personSource]period{}}
	for target, key := range targets {
		if span, ok := active[key.key]; ok {
			v.people.objects[target] = span
			v.people.keys[key] = span
		}
	}
	return nil
}

// approvedPeople 从当前企业获准的各账套收集一次查询需要的键。
func approvedPeople(catalogs map[int64]scopecatalog.Catalog) (map[personTarget]personSource, map[string]bool) {
	targets := map[personTarget]personSource{}
	keys := map[string]bool{}
	for book, c := range catalogs {
		for _, item := range c.Items {
			for _, obj := range item.Objects {
				// 相同文字的其他类别不是人员对象。
				if obj.Kind == "PERSON" {
					targets[personTarget{book, obj}] = personSource{book, c.Version, obj.Key, obj.Group}
					keys[obj.Key] = true
				}
			}
		}
	}
	return targets, keys
}

// person 旧企业没有组织投影时也不能默认接受无绑定或未核准的人员。
func (v *View) person(book int64, o scopecatalog.Object) (period, bool) {
	if v == nil {
		return period{}, false
	}
	p, ok := v.people.objects[personTarget{book, o}]
	return p, ok
}

// personUntil 检查旧分配和旧范围的签发时间，身份换绑后需重新核准。
func (v *View) personUntil(sc *ent.HcmMemberScope, assigned, end time.Time) (time.Time, bool) {
	if v == nil || v.tenant != sc.TenantID {
		return time.Time{}, false
	}
	key := personSource{book: sc.BookID, version: sc.SourceVersion, key: sc.ScopeKey}
	if sc.GroupKey != nil {
		key.group = *sc.GroupKey
	}
	p, ok := v.people.keys[key]
	if !ok || sc.CreatedAt.Before(p.changed) || assigned.Before(p.changed) {
		return time.Time{}, false
	}
	// 人员成员期限不能被更长的授权窗口覆盖。
	end = earlier(end, p.next)
	return end, sc.ValidFrom.Before(end)
}

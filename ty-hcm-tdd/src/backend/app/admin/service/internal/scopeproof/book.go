// 只有当前成员至少拥有一项未被拒绝的实际范围，才提供该业务账套。
package scopeproof

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/pkg/entgo/viewer"
)

// Book 仅供身份层合并管理和本人业务候选。
type Book struct {
	ID   int64  // 账套稳定标识。
	Name string // 账套名称。
}

// activity 保持单账套独立核验，不把其他账套拒绝或授权混进本账套。
type activity struct {
	*reader                       // 当前账套与分配。
	refs    references            // 本账套的有效目录。
	active  map[int64]bool        // 仅此成员在本账套的角色。
	grants  []*ent.HcmGrant       // 本账套已分配角色的授权修订。
	scopes  []*ent.HcmMemberScope // 本账套的成员范围。
}

// BusinessBooks 与本人范围查询共用身份和授权条件，在调用者事务内完成。
func BusinessBooks(ctx context.Context, db *ent.Client, k Key) ([]Book, error) {
	s, err := principal(viewer.NewSystemViewerContext(ctx), db, k)
	if err != nil || s == nil {
		return nil, err
	}
	rows, err := s.currentAssignments()
	if err != nil || len(rows) == 0 && len(s.direct) == 0 {
		return nil, err
	}
	books, err := s.enabledBooks(rows).Order(ent.Asc(hcmbook.FieldID)).All(s.ctx)
	if err != nil || len(books) == 0 {
		return nil, err
	}
	// 核准目录与平台角色、有效分配在本次查询内一次性合并。
	data, err := s.activities(books, rows)
	if err != nil || len(data) == 0 {
		return nil, err
	}
	return data.results(books)
}

// batch 各账套共享批量读取的授权资料，数据库访问次数不随账套数增长。
type batch map[int64]*activity

// activities 只为有效目录加载平台权限和实际成员范围。
func (s *reader) activities(books []*ent.HcmBook, rows []*ent.HcmAssignment) (batch, error) {
	ids := bookIDs(books)
	cats, err := scopecatalog.LoadMany(s.k.TenantID, ids)
	if err != nil || len(cats) == 0 {
		return nil, err
	}
	if err = s.loadOrganizations(ids); err != nil {
		return nil, err
	}
	data := make(batch)
	var items []scopeitem.Item
	// 每个账套独立索引目录项和业务期限。
	for _, b := range books {
		if cat := cats[b.ID]; len(cat.Items) > 0 {
			refs, list := indexCatalog(s.organizations.Catalog(cat))
			data[b.ID] = s.activity(b, refs)
			items = append(items, list...)
		}
	}
	data.assign(s, rows)
	return data, data.load(s, items, ids)
}

// bookIDs 为目录和权限查询提供同一份账套清单。
func bookIDs(books []*ent.HcmBook) []int64 {
	ids := make([]int64, 0, len(books))
	for _, b := range books {
		ids = append(ids, b.ID)
	}
	return ids
}

// indexCatalog 以资源、动作和目录版本核对实际授权。
func indexCatalog(cat scopecatalog.Catalog) (references, []scopeitem.Item) {
	refs := references{version: cat.Version, items: make(map[action]scopecatalog.Item)}
	list := make([]scopeitem.Item, 0, len(cat.Items))
	for _, item := range cat.Items {
		list = append(list, platform(item))
		refs.items[action{item.Resource, item.Action}] = item
	}
	return refs, list
}

// activity 单账套读取器共享当前身份，独立保存分配明细。
func (s *reader) activity(book *ent.HcmBook, refs references) *activity {
	local := *s
	local.book = book
	local.direct = nil
	local.assignments = make(map[int64]*ent.HcmAssignment)
	return &activity{reader: &local, refs: refs, active: make(map[int64]bool)}
}

// assign 同时建立批量查询所需的分配和单个账套内的有效角色集合。
func (data batch) assign(s *reader, rows []*ent.HcmAssignment) {
	for _, g := range s.direct {
		if d := data[g.BookID]; d != nil {
			d.direct = append(d.direct, g)
		}
	}
	s.assignments = make(map[int64]*ent.HcmAssignment)
	for _, a := range rows {
		if d := data[a.BookID]; d != nil {
			s.assignments[a.ID] = a
			d.assignments[a.ID] = a
			d.active[a.RoleID] = true
		}
	}
}

// load 权限投影为企业共用，授权修订和范围逐项匹配本账套。
func (data batch) load(s *reader, items []scopeitem.Item, ids []int64) error {
	links, err := scopeitem.Active(s.ctx, s.db, items)
	if err != nil {
		return err
	}
	roles, err := s.projection()
	if err != nil {
		return err
	}
	for _, d := range data {
		d.refs.links, d.refs.roles = links, roles
	}
	return data.terms(s, ids)
}

// terms 不允许同一成员在甲账套获得的角色参与乙账套判断。
func (data batch) terms(s *reader, ids []int64) error {
	grants, err := s.currentGrants(ids...)
	if err != nil {
		return err
	}
	for _, g := range grants {
		if d := data[g.BookID]; d != nil && d.active[g.RoleID] {
			d.grants = append(d.grants, g)
		}
	}
	return data.linkScopes(s, ids)
}

// linkScopes 同时核对账套标识与分配标识。
func (data batch) linkScopes(s *reader, ids []int64) error {
	rows, err := s.scopeRows(ids...)
	if err != nil {
		return err
	}
	for _, sc := range rows {
		if d := data[sc.BookID]; d != nil && d.assignments[sc.AssignmentID] != nil {
			d.scopes = append(d.scopes, sc)
		}
	}
	return nil
}

// results 任何候选判定失败时整批中止，避免错误地把多账套变成唯一候选。
func (data batch) results(books []*ent.HcmBook) ([]Book, error) {
	var out []Book
	for _, b := range books {
		if data[b.ID] == nil {
			continue
		}
		// 只处理本次加载到完整目录的账套。
		ok, err := data[b.ID].available()
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, Book{ID: b.ID, Name: b.Name})
		}
	}
	return out, nil
}

// available 直接复用本人事项、拒绝、完整叶级对象和有效期的交集判定。
func (d *activity) available() (bool, error) {
	allowed, err := d.combine(d.refs, d.grants)
	if err != nil {
		return false, err
	}
	if len(d.personal) > 0 {
		return true, nil
	}
	// 任意单条有效范围通过即可成为候选。
	for _, sc := range d.scopes {
		if _, ok := d.row(sc, allowed[sc.GrantID]); ok {
			return true, nil
		}
	}
	return false, nil
}

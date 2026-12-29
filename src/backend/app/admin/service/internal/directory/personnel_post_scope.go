// 公司门店和选岗共用当日核准名册及原发单授权。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"strings"
	"time"
)

// entryScopesPage 可在选公司和门店以前独立读取。
func (s SelfAccess) entryScopesPage(ctx context.Context, q *api.EntryPostQuery) (*api.EntryPostPage, error) {
	if q.Store != "" || q.Company != "" || q.Employment != "" || q.Page != 0 || q.PageSize != 0 {
		return nil, roles.ErrInvalid
	}
	return readPersonnel(ctx, s, func(ctx context.Context, r personnelRead) (*api.EntryPostPage, error) {
		day := q.Day
		if day == "" {
			day = r.q.Date
		}
		date, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return nil, roles.ErrInvalid
		}
		// 门店授权以当前时刻为准，目录以选岗日期为准。
		l := perstore.Lookup{Tenant: r.q.Tenant, Book: r.q.Book, Day: date}
		return r.scopeOptions(ctx, l)
	})
}

// scopeOptions 限定已有发起权限的门店，禁止借目录读取未授权公司。
func (r personnelRead) scopeOptions(ctx context.Context, l perstore.Lookup) (*api.EntryPostPage, error) {
	stores := r.issueStoreIDs()
	if len(stores) == 0 {
		return nil, roles.ErrForbidden
	}
	return r.storePairs(ctx, l, stores)
}

// issueStoreIDs 使用当前授权核对每个目录项。
func (r personnelRead) issueStoreIDs() []int64 {
	stores := []int64{}
	for _, row := range r.proof.Rows {
		if id, err := parseStore(row.Key); err == nil && row.Kind == "STORE" && r.matchStoreKey(row.Key, "entry") {
			stores = append(stores, int64(id))
		}
	}
	return stores
}

// storePairs 只读取核准归属。
func (r personnelRead) storePairs(ctx context.Context, l perstore.Lookup, stores []int64) (*api.EntryPostPage, error) {
	rows, err := l.EntryScopePosts(ctx, r.db, stores)
	if err != nil || len(rows) == 0 {
		return &api.EntryPostPage{}, err
	}
	// 公司与门店分别验权。
	var companies []string
	for _, v := range rows {
		companies = append(companies, v.CompanyKey)
	}
	fields, err := perstore.LoadFieldVersions(ctx, r.db, l.Tenant, companies)
	if err != nil {
		return nil, err
	}
	return r.scopeNames(ctx, l, scopeKeys(rows, fields), fields)
}

// scopeKeys 同店多个岗位仅保留一条归属。
func scopeKeys(rows []*ent.HcmPerPostVersion, f perstore.FieldVersions) []data.NameKeys {
	var out []data.NameKeys
	seen := map[data.NameKeys]bool{}
	for _, v := range rows {
		k := data.NameKeys{Company: v.CompanyKey, Store: fmt.Sprint(v.OrgID)}
		m, ok := f.Resolve(v.CompanyKey, v.OrgID)
		if seen[k] || !ok || v.CompanyKey != v.EmployerKey || !m.Matrix.Allows("arrange", "company", false) || !m.Matrix.Allows("arrange", "store", false) {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// scopeNames 仅给已获权归属补名称。
func (r personnelRead) scopeNames(ctx context.Context, l perstore.Lookup, keys []data.NameKeys, fields perstore.FieldVersions) (*api.EntryPostPage, error) {
	names, err := data.LoadPersonnelNames(ctx, r.db, data.NameBatch{Tenant: uint32(l.Tenant), Book: l.Book, Day: l.Day, Rows: keys})
	if err != nil {
		return nil, err
	}
	out := &api.EntryPostPage{ScopeObjects: map[string]string{}}
	// 对象编号只随通过公司和门店矩阵的可选项返回。
	for i, k := range keys {
		if id := r.issueObject(k.Store); id != "" {
			out.ScopeObjects[k.Store] = id
		}
		orgID, _ := parseStore(k.Store)
		v, _ := fields.Resolve(k.Company, int64(orgID))
		out.Scopes = append(out.Scopes, &api.EntryScopeOption{Company: k.Company, CompanyName: names[i].Company, Store: k.Store, StoreName: names[i].Store, Editable: pageEditable(v.Matrix)})
	}
	return out, nil
}

// postPath 只返回所选门店的直系组织，其他分支不进入响应。
func (p *postPage) postPath(rows []*ent.HcmPerPostVersion) error {
	p.titles = map[string]string{}
	if !p.fields.Allows("arrange", "store", false) || !p.fields.Allows("arrange", "company", false) {
		return nil
	}
	day := p.lookup.Day
	tree, err := p.Tx.HcmOrgVersion.Query().Where(org.TenantID(p.lookup.Tenant), org.Status("ON"), org.ValidFromLTE(day),
		org.Or(org.ValidUntilIsNil(), org.ValidUntilGT(day))).Select(org.FieldOrgID, org.FieldParentID, org.FieldName).All(p.ctx)
	if err != nil {
		return err
	}
	p.path = entryOrgPath(tree, rows[0].OrgID)
	return nil
}

// entryOrgPath 按根到门店顺序组成路径。
func entryOrgPath(tree []*ent.HcmOrgVersion, id int64) string {
	byID := map[int64]*ent.HcmOrgVersion{}
	for _, v := range tree {
		byID[v.OrgID] = v
	}
	// 循环或断链不展示不完整路径。
	var path []string
	for v := byID[id]; v != nil && len(path) < len(tree); v = byID[*v.ParentID] {
		path = append(path, v.Name)
		if v.ParentID == nil {
			slices.Reverse(path)
			return strings.Join(path, " / ")
		}
	}
	return ""
}

// managerLabels 不把其他岗位的人员混入本行。
func (p *postPage) managerLabels(o *api.EntryPostOption, r *ent.HcmPerPostVersion) {
	p.addManagers(o, r.PositionKey, o.Candidates)
	if r.ReportsTo != nil && *r.ReportsTo != r.PositionKey {
		p.addManagers(o, *r.ReportsTo, o.Suggested)
	}
}

// addManagers 仅装配已核准的人员键。
func (p *postPage) addManagers(o *api.EntryPostOption, key string, ids []string) {
	for _, id := range ids {
		o.Managers = append(o.Managers, &api.EntryManagerOption{Key: id, Name: p.names[id], Position: key, PositionName: p.titles[key]})
	}
}

// issueObject 仍以该授权对象的当前目录与拒绝记录为准。
func (r personnelRead) issueObject(store string) string {
	for _, row := range r.proof.Rows {
		if row.Kind != "STORE" || row.Key != store {
			continue
		}
		if k, ok := r.matchStore(row.ObjectID, "entry"); ok && k == store {
			return row.ObjectID
		}
	}
	return ""
}

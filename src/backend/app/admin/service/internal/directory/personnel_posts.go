// 选择资料沿用入职操作权限、资料矩阵、当日名册和送审余额。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// postPage 仅在本次授权事务使用的页面条件。
type postPage struct {
	*entrySession                       // 入职经办权限
	lookup        perstore.Lookup       // 业务日
	fields        per.FieldMatrix       // 本店资料权限
	managers      map[string][]string   // 按岗位分组的有效上级
	groups        []*perstore.DutyFacts // 工资组合
	names         map[string]string     // 候选上级姓名
	titles        map[string]string     // 候选岗位名称
	path          string                // 门店路径
	labor         bool                  // 劳务关系
}

// EntryPosts 授权先于名册及总数查询。
func (s SelfAccess) EntryPosts(ctx context.Context, q *api.EntryPostQuery) (*api.EntryPostPage, error) {
	if q.GetScopesOnly() {
		return s.entryScopesPage(ctx, q)
	}
	return s.selectedEntryPosts(ctx, q)
}

// selectedEntryPosts 用工类型由当次选择指定。
func (s SelfAccess) selectedEntryPosts(ctx context.Context, q *api.EntryPostQuery) (*api.EntryPostPage, error) {
	day, err := time.Parse(time.DateOnly, q.GetDay())
	if err != nil || !validKey(q.Company) || q.PageSize > 100 {
		return nil, roles.ErrInvalid
	}
	kind, err := issueRelation(q.Employment)
	if q.Employment != "" && err != nil {
		return nil, err
	}
	// 同一事务读取动作、字段和业务资料。
	return personnelWork(ctx, s, personnelReadOnly, func(w *workSession) (*api.EntryPostPage, error) {
		e, err := w.prepareEntry(s, q.Store)
		if err != nil {
			return nil, err
		}
		e.company = q.Company
		l := perstore.Lookup{Tenant: int64(w.Actor.TenantID), Book: w.Actor.BookID, Store: e.store, Day: day}
		p := postPage{entrySession: e, lookup: l, labor: kind == "LABOR"}
		return p.list(q)
	})
}

// arrangementMatrix 由实际公司、门店核准版本决定能否查看岗位和工资资料。
func (e *entrySession) arrangementMatrix() (per.FieldMatrix, error) {
	store, err := parseStore(e.store)
	if err != nil {
		return nil, err
	}
	f, err := perstore.LoadFieldVersions(e.ctx, e.Tx.Client(), int64(e.Actor.TenantID), []string{e.company})
	if err != nil {
		return nil, err
	}
	v, ok := f.Resolve(e.company, int64(store))
	if !ok || !v.Matrix.Allows("arrange", "position", false) {
		return nil, roles.ErrForbidden
	}
	return v.Matrix, nil
}

// list 先按有效岗位排序，固定页长后再批量计算余额。
func (p *postPage) list(q *api.EntryPostQuery) (*api.EntryPostPage, error) {
	m, err := p.arrangementMatrix()
	if err != nil {
		return nil, err
	}
	p.fields = m
	rows, err := p.lookup.PostOptions(p.ctx, p.Tx.Client(), q.Company)
	if err != nil {
		return nil, err
	}
	if err = p.selectable(rows); err != nil {
		return nil, err
	}
	// 缺省页码为一，页长二十。
	out := &api.EntryPostPage{Editable: pageEditable(m), Total: uint32(len(rows)), Page: max(1, q.Page), PageSize: q.PageSize}
	if out.PageSize == 0 {
		out.PageSize = 20
	}
	start := min(uint64(out.Page-1)*uint64(out.PageSize), uint64(len(rows)))
	end := min(start+uint64(out.PageSize), uint64(len(rows)))
	return out, p.project(out, rows[start:end])
}

// selectable 未授权的字段不加载原件或名称。
func (p *postPage) selectable(rows []*ent.HcmPerPostVersion) error {
	if len(rows) == 0 {
		return nil
	}
	var err error
	if p.fields.Allows("arrange", "supervisor", false) {
		p.names = map[string]string{}
		p.managers, err = p.lookup.ManagerOptions(p.ctx, p.Tx.Client(), rows, p.names)
		if err != nil {
			return err
		}
	}
	// 工资组可见性独立于金额。
	if p.fields.Allows("arrange", "payGroup", false) {
		p.groups, err = p.lookup.PayOptions(p.ctx, p.Tx.Client(), p.company)
	}
	if err != nil {
		return err
	}
	return p.postPath(rows)
}

// project 岗位和工资组名称合并为一次公共批量查询。
func (p *postPage) project(out *api.EntryPostPage, rows []*ent.HcmPerPostVersion) error {
	balances, err := data.PostBalances(p.ctx, p.Tx, rows, p.lookup.Day)
	if err != nil {
		return err
	}
	names, err := p.labels(rows)
	if err != nil {
		return err
	}
	// 不返回编制占用者。
	for i, r := range rows {
		out.Items = append(out.Items, p.option(r, balances[i], names[i]))
	}
	// 工资单位和币种跟随被核准的组合。
	for i, g := range p.groups {
		out.Groups = append(out.Groups, &api.EntryPayOption{Group: g.PayGroup, Name: names[len(rows)+i].PayGroup, Currency: g.Currency, Unit: g.Unit, PolicyKey: g.Payroll.PolicyKey})
	}
	return nil
}

// labels 只请求实际获权显示的名称。
func (p *postPage) labels(rows []*ent.HcmPerPostVersion) ([]data.NameKeys, error) {
	b := data.NameBatch{Tenant: p.Actor.TenantID, Book: p.Actor.BookID, Day: p.lookup.Day}
	for _, r := range rows {
		k := data.NameKeys{Position: fmt.Sprint(r.PositionID)}
		if p.fields.Allows("arrange", "store", false) {
			k.Store = p.store
			k.Worksite = r.LocationKey
		}
		if p.fields.Allows("arrange", "department", false) {
			k.Department = fmt.Sprint(r.DepartmentID)
		}
		b.Rows = append(b.Rows, k)
	}
	// 工资组名跟在岗位名之后，回填时按批次顺序取值。
	for _, g := range p.groups {
		b.Rows = append(b.Rows, data.NameKeys{PayGroup: g.PayGroup})
	}
	return p.managerNames(b)
}

// managerNames 建议上级岗位可能不在当前页。
func (p *postPage) managerNames(b data.NameBatch) ([]data.NameKeys, error) {
	var keys []string
	for k := range p.managers {
		keys = append(keys, k)
		b.Rows = append(b.Rows, data.NameKeys{Position: k})
	}
	names, err := data.LoadPersonnelNames(p.ctx, p.Tx.Client(), b)
	if err != nil {
		return nil, err
	}
	for i, k := range keys {
		p.titles[k] = names[len(names)-len(keys)+i].Position
	}
	return names, nil
}

// option 单行只消费批量结果。
func (p *postPage) option(r *ent.HcmPerPostVersion, b per.SeatBalance, n data.NameKeys) *api.EntryPostOption {
	o := &api.EntryPostOption{Position: r.PositionKey, PositionName: n.Position, Limit: &b.Limit, Used: &b.Used, Held: &b.Held, Free: &b.Free}
	if p.fields.Allows("arrange", "relation", false) {
		o.CanExempt = &p.labor
	}
	if p.fields.Allows("arrange", "store", false) {
		o.OrganizationPath = p.path
		o.Store, o.StoreName, o.Worksite, o.WorksiteName = p.store, n.Store, r.LocationKey, n.Worksite
	}
	// 部门和上级单独核对。
	if p.fields.Allows("arrange", "department", false) {
		o.Department, o.DepartmentName = fmt.Sprint(r.DepartmentID), n.Department
	}
	o.Candidates = p.managers[r.PositionKey]
	if r.ReportsTo != nil {
		suggestManagers(o, p.managers[*r.ReportsTo])
	}
	p.managerLabels(o, r)
	return o
}

// suggestManagers 多位上级必须明确选定，不擅自取首位。
func suggestManagers(o *api.EntryPostOption, keys []string) {
	o.Suggested, o.Supervisor, o.ChooseSupervisor = keys, "", len(keys) > 1
	if len(keys) == 1 {
		o.Supervisor = keys[0]
	}
}

// selectedSupervisor 原手选路径保持不变。新页面可选上级岗位的实际任职，再由 SupervisorAt 核权。
func (e *entrySession) selectedSupervisor(key string, post *ent.HcmPerPostVersion, b issueBase) (perstore.Supervisor, error) {
	pick, err := e.supervisorChoice(key, post, b.Day)
	if err != roles.ErrConflict || !e.pageSelection || post.ReportsTo == nil {
		return pick, err
	}
	// 仅替换岗位，日期、门店和雇主都取本单核准值。
	b.Entry.Position = *post.ReportsTo
	target, err := e.issuePost(b.Entry, b.Day)
	if err != nil {
		return perstore.Supervisor{}, err
	}
	return e.supervisorChoice(key, target, b.Day)
}

// 以本次获权名单重新定位工作，不接受客户端提供的人员号。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// selectedWork 行键对应的工作，详情和「查看」共用同一种定位。
type selectedWork struct {
	item    *api.DailyRosterLine // 当次响应行
	work    per.DailyWork        // 选中的工作
	line    per.DailyLine        // 所在的名册行
	options []per.DailyWork      // 同一人可切换的各家公司
}

// findWork 每次请求重建可见集合，隐藏公司不能凭旧键读取。
func (r *dailyRead) findWork(p DailyPage, lines []per.DailyLine, key string) (selectedWork, bool) {
	for i, line := range lines {
		options := r.companyWorks(line)
		for _, w := range options {
			if item := dailyDisplay(p.Items[i], w, p.Snapshot); item.Key == key {
				return selectedWork{item, w, line, options}, true
			}
		}
	}
	return selectedWork{}, false
}

// selectedDetail 只能切到同一页在职人员的另一个可见公司。
func (r *dailyRead) selectedDetail(p DailyPage, lines []per.DailyLine, key string, out *api.DailyRosterReply) (*api.DailyRosterReply, error) {
	s, ok := r.findWork(p, lines, key)
	if !ok {
		return nil, roles.ErrForbidden
	}
	// 只有被选中的原工作可把返聘动作带入详情。
	if dailyIdentity(s.work) == dailyIdentity(s.line.Work) && r.canRehire(s.line) {
		s.item.Actions = append(s.item.Actions, "REHIRE")
	}
	if err := r.loadSelected(s.item, s.work, s.options, p.Snapshot); err != nil {
		return nil, err
	}
	out.Items = []*api.DailyRosterLine{s.item}
	return out, r.openDetail(out, s.work)
}

// loadSelected 切换后所有字段取自新工作。
func (r *dailyRead) loadSelected(item *api.DailyRosterLine, w per.DailyWork, options []per.DailyWork, snapshot string) error {
	item.Fields = w.Display()
	if err := r.showCompanies(item, options, snapshot); err != nil {
		return err
	}
	return r.expandDetail(item, w)
}

// companyWorks 只从已经逐岗核权的在职集合挑选另一家公司。
func (r *dailyRead) companyWorks(line per.DailyLine) []per.DailyWork {
	out := []per.DailyWork{line.Work}
	if !line.Multiple {
		return out
	}
	seen := map[uint32]bool{line.Work.CompanyID: true}
	for _, w := range r.active {
		if w.Root == line.Work.Root && !seen[w.CompanyID] && w.Kind == "PRIMARY" && w.Fields["company"] != "" && r.rows[dailyIdentity(w)].Request.State == "ACTIVE" {
			out = append(out, w)
			seen[w.CompanyID] = true
		}
	}
	return out
}

// showCompanies 每个入口仍绑定原筛选和当前登录。
func (r *dailyRead) showCompanies(item *api.DailyRosterLine, rows []per.DailyWork, snapshot string) error {
	if len(rows) < 2 || rows[0].Fields["company"] == "" {
		return nil
	}
	var keys []data.NameKeys
	for _, w := range rows {
		keys = append(keys, pageKeys(w.Fields))
	}
	names, err := r.labels(keys)
	if err != nil {
		return err
	}
	// 切换只传本次快照签出的定位键。
	item.Companies = map[string]string{}
	for i, w := range rows {
		item.Companies[rosterSeal("daily-line", snapshot, dailyIdentity(w))] = names[i].Company
	}
	return nil
}

// pageDetail 工作归属、有效字段和同一次历史读取不可分开。
type pageDetail struct {
	*dailyRead                       // 持锁的名册
	job        *ent.HcmPerEmployment // 选中工作
	row        DailyAssignment       // 已核权来源
	matrix     per.FieldMatrix       // 当前字段版
	item       *api.DailyRosterLine  // 当次响应
	day        time.Time             // 业务日期
}

// detailOf 取选中工作的授权来源和当前字段版，待入职没有在职资料可看。
func (r *dailyRead) detailOf(item *api.DailyRosterLine, w per.DailyWork) (pageDetail, error) {
	a := r.rows[dailyIdentity(w)]
	v, ok := r.versions.Resolve(a.Company, a.Org)
	if !ok || w.Kind == "ENTRY" || r.jobs[w.Segment] == nil {
		return pageDetail{}, roles.ErrForbidden
	}
	// 与当次名册共用查询业务日。
	day, err := time.Parse(time.DateOnly, r.span.From)
	return pageDetail{r, r.jobs[w.Segment], a, v.Matrix, item, day}, err
}

// expandDetail 待入职沿用入职单范围，不按在职办理。
func (r *dailyRead) expandDetail(item *api.DailyRosterLine, w per.DailyWork) error {
	if w.Kind == "ENTRY" {
		return nil
	}
	d, err := r.detailOf(item, w)
	if err != nil {
		return err
	}
	if err = d.workView(w); err != nil {
		return err
	}
	return d.privateFields()
}

// privateFields 按单项权限加载原值，任何失败都不返回部分详情。
func (d pageDetail) privateFields() error {
	if err := d.salary(); err != nil {
		return err
	}
	if d.editing {
		return d.workActions()
	}
	// 工作经办无需查阅员工私人资料。
	for _, load := range []func() error{d.photos, d.note, d.personal, d.profileActions} {
		if err := load(); err != nil {
			return err
		}
	}
	d.noteAction()
	return d.workActions()
}

// workActions 当日名册与草稿共用工作版本、动作与办理定位。
func (d pageDetail) workActions() error {
	d.buttons()
	if len(d.item.Actions) > 0 {
		d.item.EmploymentNo = d.job.EmploymentNo
	}
	return d.exitOptions()
}

// readable 始终用本工作同一字段矩阵。
func (d pageDetail) readable(k string) bool {
	return d.row.detailReadable(d.row.Work.Root, d.matrix, k)
}

// workView 用真实段的终止日替换名册查询窗口的裁剪上界。
func (d pageDetail) workView(w per.DailyWork) error {
	rows, err := d.Tx.HcmPerSegment.Query().Where(seg.TenantID(d.job.TenantID), seg.EmploymentID(d.job.ID), seg.ReplacedByIsNil(), seg.ValidFromLTE(d.day)).
		Order(ent.Desc(seg.FieldValidFrom), ent.Asc(seg.FieldID)).All(d.ctx)
	if err != nil {
		return err
	}
	t := DetailTarget{DetailScope: DetailScope{Employment: d.job.ID, Company: w.CompanyID}, Day: d.span.From}
	b := DetailBasis{Target: t, Principal: d.basis.Principal, Today: d.basis.Today, Work: w, Current: d.row.Request.State == "ACTIVE"}
	// 只将已授权的当日段送入现有详情投影。
	for _, post := range d.basis.Works {
		if post.Job == w.Job && post.CompanyID == w.CompanyID && post.Root == w.Root {
			b.Posts = append(b.Posts, post)
		}
	}
	q := DetailRequest{Target: t, Principal: b.Principal, Return: per.DailyQuery{Tab: "ALL", Day: t.Day}}
	view, err := q.Read(func(DetailTarget) (DetailBasis, error) { return b, nil })
	if err != nil {
		return err
	}
	return d.present(view, rows)
}

// postFields 限制岗位子行，不重复携带人员资料。
func postFields(fields map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range []string{"store", "department", "position"} {
		if v, ok := fields[k]; ok {
			out[k] = v
		}
	}
	return out
}

// present 当日岗位和可见历史按同一次工作核对。
func (d pageDetail) present(v DetailView, rows []*ent.HcmPerSegment) error {
	byID := map[int64]*ent.HcmPerSegment{}
	for _, s := range rows {
		byID[s.ID] = s
	}
	for _, w := range v.Posts {
		if s := byID[w.SegmentID]; s != nil {
			d.item.Posts = append(d.item.Posts, d.activePost(s, postFields(w.Fields)))
		}
	}
	// 没有历史权限时不构造历史结果。
	if d.readable("history.position") {
		if err := d.history(rows); err != nil {
			return err
		}
	}
	return d.postNames()
}

// postNames 所有岗位名称同批读取，历史事件按当时的组织版本。
func (d pageDetail) postNames() error {
	posts := append(append([]*api.DailyPost{}, d.item.Posts...), d.item.Events...)
	keys := make([]data.NameKeys, len(posts))
	for i, p := range posts {
		keys[i] = pageKeys(p.Fields)
	}
	names, err := d.labels(keys)
	if err != nil {
		return err
	}
	for i, p := range posts {
		// 当前岗位取业务日，历史岗位取起始日。
		p.Names = pageLabels(p.Fields, names[i])
		if i >= len(d.item.Posts) && p.From != "" {
			d.historicalOrg(p)
		}
	}
	return nil
}

// post 结束日使用含当天的最后工作日。
func (d pageDetail) post(s *ent.HcmPerSegment, fields map[string]string) *api.DailyPost {
	p := &api.DailyPost{Kind: s.Kind, Fields: fields}
	if d.readable("date") {
		p.From = s.ValidFrom.Format(time.DateOnly)
		if s.ValidUntil != nil {
			p.LastDay = s.ValidUntil.AddDate(0, 0, -1).Format(time.DateOnly)
		}
	}
	return p
}

// history 每一段按原门店和工资组单独验权，不用当前门店代替。
func (d pageDetail) history(rows []*ent.HcmPerSegment) error {
	var revs []int64
	for _, s := range rows {
		v, ok := d.versions.Resolve(d.row.Company, s.OrgID)
		if !ok || !d.historyScope(s) {
			continue
		}
		fields := d.historyFields(s, v.Matrix)
		if len(fields) == 0 {
			continue
		}
		d.item.Events = append(d.item.Events, d.post(s, fields))
		revs = append(revs, s.RevisionID)
	}
	return d.historyNames(revs)
}

// historicalOrg 利用名册已核实的历史组织树，不回退到现值。
func (d pageDetail) historicalOrg(p *api.DailyPost) {
	for _, k := range []string{"store", "department"} {
		id, ok := p.Fields[k]
		if !ok {
			continue
		}
		p.Names[k] = data.MissingName
		for _, node := range d.org.Nodes {
			if fmt.Sprint(node.ID) == id && node.From <= p.From && (node.Until == "" || node.Until > p.From) && node.Name != "" {
				p.Names[k] = node.Name
			}
		}
	}
}

// historyScope 原段开始时必须也由当前账套覆盖。
func (d pageDetail) historyScope(s *ent.HcmPerSegment) bool {
	if _, ok := d.active[s.SegmentNo]; ok {
		return true
	}
	day := orgfacts.Period{From: s.ValidFrom.Format(time.DateOnly), Until: s.ValidFrom.AddDate(0, 0, 1).Format(time.DateOnly)}
	links, err := d.visibleBooks(orgfacts.Assignment{TenantID: d.Actor.TenantID, OrgID: uint32(s.OrgID), Period: day})
	if err != nil {
		return false
	}
	for _, link := range links {
		if link.BookID == d.Actor.BookID && link.Period == day {
			return true
		}
	}
	return false
}

// historyFields 必须在获权工作门店内，另核对历史列。
func (d pageDetail) historyFields(s *ent.HcmPerSegment, m per.FieldMatrix) map[string]string {
	store := fmt.Sprint(s.OrgID)
	for _, p := range d.permits {
		if !p.matches(store, s.PayGroup) {
			continue
		}
		a := d.row
		if _, ok := d.active[s.SegmentNo]; !ok {
			a.Request.Date = s.ValidFrom.Format(time.DateOnly)
		}
		// 每次只核一份完整授权。
		a.Request.Action, a.Request.Group, a.Request.Objects = p.item.Action, s.PayGroup, []string{p.row.ObjectID}
		a.Grants = []policy.Grant{p.grant(a.Request)}
		if !a.detailReadable(a.Work.Root, m, "history.position") {
			continue
		}
		a.Work.Fields = segmentFields(s)
		return postFields(a.columns(per.FieldAccess{Subject: a.Work.Root}, m))
	}
	return nil
}

// segmentFields 历史岗位使用原始段的门店与部门。
func segmentFields(s *ent.HcmPerSegment) map[string]string {
	fields := map[string]string{"store": fmt.Sprint(s.OrgID), "position": s.PositionKey}
	if s.DepartmentID != nil {
		fields["department"] = fmt.Sprint(*s.DepartmentID)
	}
	return fields
}

// buttons 只提示当前有效的提交授权，办理时仍按完整命令复核。
func (d pageDetail) buttons() {
	if d.row.Request.State != "ACTIVE" || d.span.From != d.basis.Today || d.row.Work.Root == d.row.Request.Actor {
		return
	}
	for _, axis := range workAxes() {
		// 只有试用期才能办理转正。
		if axis == "STATUS" && d.row.Work.Fields["status"] != "PROBATION" {
			continue
		}
		q := workSubmit(d.row.Request, axis)
		for _, p := range d.filePermits(q.Action) {
			if d.actionAllowed(q, p) {
				d.recordAction(q.Action, p.row.ObjectID)
				break
			}
		}
	}
}

// actionAllowed 普通操作按提交动作验权，调薪要求同一授权能读能写。
func (d pageDetail) actionAllowed(q policy.Request, p filePermit) bool {
	return p.row.Key == fmt.Sprint(d.row.Org) && workSubmitAllowed(q, p) && (q.Action != "pay_change" || d.matrix.Allows("handle", "salary", true))
}

// recordAction 只有原授权对象能用于提交，不能从门店号猜测对象。
func (d pageDetail) recordAction(action, object string) {
	if d.item.ActionObjects == nil {
		d.item.ActionObjects = map[string]string{}
	}
	d.item.ActionObjects[action] = object
	d.item.Actions = append(d.item.Actions, action)
	version := fmt.Sprint(d.job.Version)
	d.item.EmploymentVersion = &version
}

// activePost 原岗信息只随当天可见的任职返回，不补齐历史段。
func (d pageDetail) activePost(s *ent.HcmPerSegment, fields map[string]string) *api.DailyPost {
	p := d.post(s, fields)
	if d.row.Request.State == "ACTIVE" && d.span.From == d.basis.Today && d.readable("position") {
		p.SegmentNo = &s.SegmentNo
		p.Fte = &s.Fte
	}
	return p
}

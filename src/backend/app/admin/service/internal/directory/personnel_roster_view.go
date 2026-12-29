// 经批准的字段才能排序和筛选，行键、摘要与内部标识不直接复用。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perroll"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// project 先核对授权和期间，再做筛选、投影与计数。
func (x *rosterSession) project(f rosterFact, p rosterProjection, span orgfacts.Period) error {
	r := proto.Clone(f.raw).(*api.PersonnelRosterItem)
	var err error
	// 旧段未记录部门时才按当期组织路径补取。
	if r.Department == "" {
		if r.Department, err = x.department(f.org, span.From); err != nil {
			return err
		}
	}
	r.First = span.From
	if r.Last, err = per.InclusiveLast(span); err != nil {
		return err
	}
	// 先验证期间，再核对已批准的原文条件。
	values := rosterValues(r)
	for k, v := range rosterFilters(x.query) {
		if !f.matchesFilter(k, v, values[k]) {
			return nil
		}
	}
	x.addVisibleShare(f, p.single(x.query), span)
	x.line(r, f, p, values[x.query.OrderBy])
	return nil
}

// line 同一段的多个授权不可重复计数。
func (x *rosterSession) line(r *api.PersonnelRosterItem, f rosterFact, p rosterProjection, order string) {
	r.Key = rosterSeal("line", x.identity, r.SegmentNo, r.CaseId, r.RevisionNo)
	line := &rosterLine{output: r, person: f.person, view: p, permit: p.single(x.query), primary: f.primary, currentOrg: f.currentOrg, group: r.PayGroup, company: r.Company, day: r.First}
	line.employment = f.employment
	line.item = per.RosterItem{Key: r.Key, Store: r.Store, Sort: order}
	if f.person != nil {
		line.item.Person, line.item.Employment, line.item.Segment = r.PersonNo, r.EmploymentNo, r.SegmentNo
	}
	x.collect(line)
}

// collect 同一段只计一次，按最早可见期间展示，同日优先采用本账主核算。
func (x *rosterSession) collect(line *rosterLine) {
	r := line.output
	x.sources = append(x.sources, orgDigest(r))
	old := x.rows[r.Key]
	if old != nil && (old.day < line.day || old.day == line.day && (old.primary || !line.primary)) {
		return
	}
	line.view.mask(r)
	x.rows[r.Key] = line
}

// rosterValues 与授权白名单使用同一列名。
func rosterValues(r *api.PersonnelRosterItem) map[string]string {
	return map[string]string{"name": r.GetName(), "personNo": r.PersonNo, "staffNo": r.StaffNo, "company": r.Company, "store": r.Store,
		"department": r.Department, "payGroup": r.PayGroup, "relation": r.Relation, "status": r.Status, "employmentNo": r.EmploymentNo, "segmentNo": r.SegmentNo}
}

// mask 每个字段均独立按获准的用途投影，禁止直出内部摘要。
func (p rosterProjection) mask(r *api.PersonnelRosterItem) {
	// 姓名无原文资格时连字段都不下发，保留 nil 与空文本的区别。
	if p.mode("name") != "read" {
		r.Name = nil
	}
	fields := map[string]*string{"personNo": &r.PersonNo, "staffNo": &r.StaffNo, "company": &r.Company,
		"store": &r.Store, "department": &r.Department, "payGroup": &r.PayGroup, "relation": &r.Relation, "status": &r.Status,
		"employmentNo": &r.EmploymentNo, "segmentNo": &r.SegmentNo, "position": &r.Position, "note": &r.Note}
	for k, v := range fields {
		*v = perstore.RosterField(*v, p.mode(k))
	}
	// 关联键和日期不允许用掩码值冒充有效引用。
	if p.mode("origin") != "read" {
		r.CaseId, r.RevisionNo, r.AppliedAt = "", "", ""
	}
	if p.mode("period") != "read" {
		r.First, r.Last = "", ""
	}
	if p.mode("status") != "read" {
		r.Kind = ""
	}
}

// RosterBasis 接收当前绑定下经 0012 整行裁剪的关系及事实水位，不能用前端行或缓存组装。
type RosterBasis struct {
	phoneOwners map[string]phoneOwner // 只用于锁内核对手机资料所属的人员和工作，不进入视图
	observation string                // 仅能在本次资料授权核定的观察日内使用
	Shares      *perroll.DailyShares  // 无汇总权时不加载
	Today       string                // 账套当地业务日
	Principal   string                // 企业账套及当前身份、绑定摘要
	Scope       string                // 本次可见范围摘要
	Epoch       string                // 当前权限代次
	Watermark   string                // 有权事实水位
	Works       []per.DailyWork       // 只含单份完整授权内的列和历史号
}

// RosterView 对外仅投影显示列与获权标签。
type RosterView struct {
	Support    []string          // 实际支援店
	Reentering bool              // 可见重入标签
	Progress   string            // 有效待入职的处理进度
	Fields     map[string]string // 获权的业务列
	Multiple   bool              // 同时任职标签
}

// DailyPage 保留授权后而非页内的总数。
type DailyPage struct {
	FTE      string       // 空为不展示，明确零保留
	Segments int          // 命中的在职段
	Page     int          // 实际返回页
	Snapshot string       // 当前查询、身份和事实凭据
	Reset    bool         // 失效后回到第一页
	Items    []RosterView // 一人一条
	Total    int          // 可见总人数
	Jobs     int          // 命中工作数
}

// Page 只按一日的完整授权投影计算，不混入旧入口的段明细。
func (b RosterBasis) Page(q per.DailyQuery) (DailyPage, error) {
	list, snapshot, err := b.currentList(q)
	if err != nil {
		return DailyPage{}, err
	}
	amount, err := b.Shares.Total(list)
	if err != nil {
		return DailyPage{}, err
	}
	out := DailyPage{FTE: amount, Segments: len(list.Active), Total: len(list.Lines), Jobs: list.Jobs, Page: max(1, q.Page), Snapshot: snapshot}
	// 旧页失效只返回当前授权下的首页，不能沿用旧位置。
	if (q.Snapshot != "" || q.Page > 1) && q.Snapshot != snapshot {
		out.Reset, out.Page = true, 1
	}
	for _, line := range list.Window(out.Page, q.Size) {
		out.Items = append(out.Items, RosterView{Support: line.Support, Fields: line.Work.Display(), Multiple: line.Multiple, Reentering: line.Reentering, Progress: line.Work.Progress})
	}
	return out, nil
}

// currentList 名册与导出共用全量筛选，凭据绑定授权范围、事实水位和排序。
func (b RosterBasis) currentList(q per.DailyQuery) (per.DailyList, string, error) {
	if b.Principal == "" || b.Epoch == "" || b.Scope == "" || b.Watermark == "" {
		return per.DailyList{}, "", roles.ErrForbidden
	}
	if q.Day == "" {
		q.Day = b.Today
	}
	if b.observation != "" && q.Day != b.observation {
		return per.DailyList{}, "", roles.ErrForbidden
	}
	list, err := q.Collect(b.Works)
	if err != nil {
		return per.DailyList{}, "", err
	}
	// 页码不影响同一份结果集的快照。
	q.Page, q.Snapshot = 0, ""
	return list, rosterSeal("daily", b.Principal, b.Scope, b.Epoch, b.Watermark, q), nil
}

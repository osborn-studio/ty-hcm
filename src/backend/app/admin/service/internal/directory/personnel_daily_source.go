// 正式名册、后台生成和下载均在本次账套事务中重取人员和资料授权。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fp "go-wind-admin/app/admin/service/internal/data/ent/hcmperfieldpolicy"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
	"time"
)

// dailyRead 每次办理均重新绑定账号、选账、企业资料及字段版本。
type dailyRead struct {
	editing bool                    // 仅投影草稿经办需要的工作资料
	self    SelfAccess              // 当前认证与资料会话
	input   *api.DailyRosterRequest // 详情原定位

	active         map[string]per.DailyWork         // 当前过滤后在职段
	*rosterSession                                  // 本次共享读或受理事务
	vault          data.SecretRepo                  // 当前企业的资料使用保护
	basis          RosterBasis                      // 本次业务日完整视图
	permits        []filePermit                     // 门店读取来源
	candidates     []DailyAssignment                // 未投影的门店候选
	versions       perstore.FieldVersions           // 公司与门店现行矩阵
	rows           map[string]DailyAssignment       // 可见工作及授权
	jobs           map[string]*ent.HcmPerEmployment // 当前工作的原始归属
	pending        map[int64]*ent.HcmPerDocket      // 仅供当次核对申请姓名
}

// DailyRequest 只接收观察条件，事实及身份来自登录。
func DailyRequest(in *api.DailyRosterRequest) per.DailyQuery {
	return per.DailyQuery{Day: in.Day, Tab: in.Tab, Page: int(in.Page), Size: int(in.Size), Search: in.Search, OrderBy: in.OrderBy, Descending: in.Descending, Filters: in.Filters, Snapshot: in.Snapshot}
}

// readDay 每次查询逐项重算，旧快照只用于判定翻页失效。
func (x *rosterSession) readDay(s SelfAccess, q per.DailyQuery, vault data.SecretRepo) (*dailyRead, error) {
	r, err := x.startDay(s, q, vault)
	if err != nil {
		return nil, err
	}
	return r, r.populateDaily(q)
}

// startDay 普通名册与失权检查共用当前登录、选账、绑定和观察日。
func (x *rosterSession) startDay(s SelfAccess, q per.DailyQuery, vault data.SecretRepo) (*dailyRead, error) {
	binding, err := x.exportIdentity(s)
	if err != nil {
		return nil, err
	}
	if q.Day == "" {
		q.Day = x.access.q.Date
	}
	day, err := time.Parse(time.DateOnly, q.Day)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	x.span = orgfacts.Period{From: q.Day, Until: day.AddDate(0, 0, 1).Format(time.DateOnly)}
	// 详情查阅留痕绑定本次重验后的账号与自然人。
	x.binding = binding
	vault.Session = x.Actor
	r := &dailyRead{self: s, rosterSession: x, vault: vault, rows: map[string]DailyAssignment{}, jobs: map[string]*ent.HcmPerEmployment{}, pending: map[int64]*ent.HcmPerDocket{}}
	// 进度与已建档分开，不能用在职资格取待入职资料。
	r.basis = RosterBasis{Today: x.access.q.Date, Principal: x.exportObject(binding), observation: q.Day}
	return r, nil
}

// populateDaily 权限、正式工作和待入职先分开读取，再统一按人统计。
func (r *dailyRead) populateDaily(q per.DailyQuery) error {
	if err := r.prepareDaily(); err != nil {
		return err
	}
	if err := r.dailyJobs(q); err != nil {
		return err
	}
	if q.Tab == "PENDING" || q.Tab == "ALL" {
		if err := r.dailyEntries(); err != nil {
			return err
		}
	}

	return r.finishDaily()
}

// prepareDaily 只选有效的名册职责，凭据绑定当前选择及权限代次。
func (r *dailyRead) prepareDaily() error {
	r.permits = append(r.filePermits("handle"), r.filePermits("storeView")...)
	if len(r.permits) == 0 {
		return roles.ErrForbidden
	}
	var proofs []string
	for _, p := range r.permits {
		r.stores[p.row.Key] = true
		proofs = append(proofs, orgDigest(p.row, p.item))
	}
	slices.Sort(proofs)
	r.basis.Scope = orgDigest(proofs)
	r.basis.Epoch = orgDigest(r.Actor.Epoch, r.Actor.Choice.Revision(), r.access.cat.Version)
	// 对照当日组织版本和账套覆盖范围。
	if err := r.organization(); err != nil {
		return err
	}
	return r.books()
}

// offer 工作经过门店、工资组、当日账套核对后才可加入候选。
func (r *dailyRead) offer(w per.DailyWork, org int64, state string, j *ent.HcmPerEmployment) error {
	span := r.span
	if state == "EXIT" {
		span = orgfacts.Period{From: w.LastDay, Until: w.Until}
	}
	links, err := r.visibleBooks(orgfacts.Assignment{TenantID: r.Actor.TenantID, OrgID: uint32(org), Period: span})
	if err != nil {
		return err
	}
	// 不能只看原始办理账套。
	for _, l := range links {
		if l.BookID == r.Actor.BookID && l.Period == span {
			r.selectPermit(w, org, state, j)
			break
		}
	}
	return nil
}

// selectPermit 单行以一份完整职责授权判断，逐叶核准后再交给名册计数。
func (r *dailyRead) selectPermit(w per.DailyWork, org int64, state string, j *ent.HcmPerEmployment) {
	for _, p := range r.permits {
		if !p.matches(fmt.Sprint(org), w.Fields["payGroup"]) {
			continue
		}
		q := r.access.q
		q.Action, q.Group, q.Objects = p.item.Action, w.Fields["payGroup"], []string{p.row.ObjectID}
		q.Date, q.State = r.span.From, state
		a := DailyAssignment{Work: w, Org: org, Company: w.Fields["company"], Request: q, Grants: []policy.Grant{p.grant(q)}}
		k := w.Segment
		// 职责优先序固定，不让同一门店的多项授权重复增加工作数。
		r.candidates = append(r.candidates, a)
		if j != nil {
			r.jobs[k] = j
		}
	}
}

// finishDaily 使用已有逐叶投影判定，快照只绑定有权的内容。
func (r *dailyRead) finishDaily() error {
	r.basis.Watermark = orgDigest("daily-empty")
	if len(r.candidates) == 0 {
		return nil
	}
	if err := r.projectDaily(); err != nil {
		return err
	}
	if len(r.rows) == 0 {
		return nil
	}
	if err := r.entryNames(); err != nil {
		return err
	}
	// 由正式原单、实际工作及主号归属共同核定最终投影。
	b, err := r.basis.ProjectStored(r.ctx, r.Tx.Client(), slices.Collect(maps.Values(r.rows)))
	if err != nil {
		return err
	}
	r.basis = b
	r.markDaily()
	return nil
}

// markDaily 按显示列固定当日结果，排序不依赖底层查询顺序。
func (r *dailyRead) markDaily() {
	b := &r.basis
	var marks []string
	for _, w := range b.Works {
		marks = append(marks, orgDigest(w))
	}
	slices.Sort(marks)
	b.Watermark = orgDigest(b.Watermark, marks)
}

// projectDaily 先核整行权限，再批量读取姓名。
func (r *dailyRead) projectDaily() error {
	var companies []string
	for _, a := range r.candidates {
		companies = append(companies, a.Company)
	}
	slices.Sort(companies)
	companies = slices.Compact(companies)
	// 先按公司定位，不使用过滤后的临时序号。
	ids, err := r.companyIDs(companies)
	if err != nil {
		return err
	}
	v, err := perstore.LoadFieldVersions(r.ctx, r.Tx.Client(), r.access.q.Tenant, companies)
	if err != nil {
		return err
	}
	r.versions = v
	// 公司编号与本次筛选无关，增权不能挤掉旧工作的导出标记。
	for _, a := range r.candidates {
		a.Work.CompanyID = ids[a.Company]
		r.projectOne(a)
	}
	return nil
}

// companyIDs 使用公司首份资料版的固定主键，后续换版不会改变排序。
func (r *dailyRead) companyIDs(companies []string) (map[string]uint32, error) {
	rows, err := r.Tx.HcmPerFieldPolicy.Query().Where(fp.TenantID(r.access.q.Tenant), fp.CompanyKeyIn(companies...), fp.OrgIDIsNil()).Select(fp.FieldID, fp.FieldCompanyKey).Order(ent.Asc(fp.FieldID)).All(r.ctx)
	if err != nil {
		return nil, err
	}
	ids := map[string]uint32{}
	for _, row := range rows {
		if row.ID <= 0 || row.ID > 1<<32-1 {
			return nil, roles.ErrConflict
		}
		if ids[row.CompanyKey] == 0 {
			ids[row.CompanyKey] = uint32(row.ID)
		}
	}
	return ids, nil
}

// projectOne 待入职与在职资料不能互换职责。
func (r *dailyRead) projectOne(a DailyAssignment) {
	k := dailyIdentity(a.Work)
	if _, ok := r.rows[k]; ok {
		return
	}
	v, ok := r.versions.Resolve(a.Company, a.Org)
	if !ok || !a.sameRead(a.Request) {
		return
	}
	// 逐列授权通过后才可绑定工作及资料。
	if _, ok = a.visible(v.Matrix); !ok {
		return
	}
	r.rows[k] = a
}

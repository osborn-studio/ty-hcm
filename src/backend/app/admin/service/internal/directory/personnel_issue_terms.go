// 发单安排只从原稿和核准目录还原，岗位、工资组、上级及金额均在本事务复核。
package directory

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	employment "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	segment "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// issuePlanTerms 保留已核安排和解析后的本人安排，密封只使用 Offer。
type issuePlanTerms struct {
	Entry   per.EntryTerms   // 已核安排
	Issue   per.IssueTerms   // 正式规则输入
	Offer   per.EntryOffer   // 已核报价
	Catalog per.EntryCatalog // 报价所用可选范围
}

// issueTerms 先按原稿还原安排，再按当天岗位、工资组和唯一上级解析。
func (e *entrySession) issueTerms(in *api.PersonnelIssueRequest, d entryRecord, subject string) (issuePlanTerms, error) {
	b, err := e.issueBase(in, d)
	if err != nil {
		return issuePlanTerms{}, err
	}
	// 岗位必须属于授权公司、门店且当日有效。
	p, err := e.issuePost(b.Entry, b.Day)
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("post: %w", err)
	}
	// 上级按当天唯一建议或人工指定复核。
	sup, key, err := e.issueSupervisor(p, b, subject, b.Entry.Supervisor)
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("supervisor: %w", err)
	}
	out, err := e.resolveIssueTerms(issueResolve{Entry: b.Entry, Post: p, Sup: sup, Key: key, Subject: subject, Day: b.Day})
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("resolve: %w", err)
	}
	return out, nil
}

// issueBase 原稿安排与业务日必须来自同一份只读快照。
func (e *entrySession) issueBase(in *api.PersonnelIssueRequest, d entryRecord) (issueBase, error) {
	entry, err := e.issueEntryTerms(in, d)
	if err != nil {
		return issueBase{}, fmt.Errorf("entryTerms: %w", err)
	}
	day, err := time.Parse(time.DateOnly, entry.Start)
	if err != nil {
		return issueBase{}, roles.ErrInvalid
	}
	return issueBase{Entry: entry, Day: day}, nil
}

// issueBase 已核安排和业务日。
type issueBase struct {
	Entry per.EntryTerms // 原稿或本次选择还原的安排
	Day   time.Time      // 岗位和上级的生效日
}

// issueEntryTerms 原稿已有安排不得被页面改写，缺项才取本次发单输入。
func (e *entrySession) issueEntryTerms(in *api.PersonnelIssueRequest, d entryRecord) (per.EntryTerms, error) {
	// 公司必须与原稿及授权企业一致。
	company, err := e.issueCompany(d.body.Data, in.GetTerms())
	if err != nil {
		return per.EntryTerms{}, err
	}
	// 门店只取授权快照，不能由页面另选。
	store, err := parseStore(e.store)
	if err != nil {
		return per.EntryTerms{}, err
	}
	v, err := issueTexts(d.body.Data, in.GetTerms())
	if err != nil {
		return per.EntryTerms{}, err
	}
	return per.EntryTerms{Company: company, Store: store, Position: v.Position, Start: v.Start, Employment: v.Employment,
		ProbationEnd: v.ProbationEnd, NoProbation: v.NoProbation, Supervisor: v.Supervisor, Seat: v.Seat, ExemptReason: v.ExemptReason,
		PayGroup: v.PayGroup, Amount: v.Amount}, nil
}

// issueTexts 原稿字段优先，缺项才使用本次操作输入。
func issueTexts(x *api.PersonnelDraftData, q *api.PersonnelIssueTerms) (entryTexts, error) {
	relation, err := issueRelation(firstText(x.GetRelation(), q.GetEmployment()))
	if err != nil {
		return entryTexts{}, err
	}
	seat := q.GetSeat()
	if seat == "" {
		seat = "COUNT"
	}
	return entryTexts{Position: firstText(x.GetPositionKey(), q.GetPosition()), Start: firstText(x.GetArrivalDate(), q.GetStart()),
		Employment: relation, ProbationEnd: q.GetProbationEnd(), NoProbation: q.GetNoProbation(), Supervisor: q.GetSupervisor(),
		Seat: seat, ExemptReason: q.GetExemptReason(), PayGroup: firstText(x.GetPayGroup(), q.GetPayGroup()), Amount: q.GetAmount()}, nil
}

// entryTexts 发单可编辑安排，关系已规范为正式规则码。
type entryTexts struct {
	Position     string // 岗位键
	Start        string // 到岗日
	Employment   string // FULL、PART_TIME、INTERN 或 LABOR
	ProbationEnd string // 试用截止
	NoProbation  bool   // 是否免试用
	Supervisor   string // 指定上级人员键
	Seat         string // COUNT 或 EXEMPT
	ExemptReason string // 免占说明
	PayGroup     string // 工资组
	Amount       string // 金额
}

// issueCompany 原稿所属雇主必须与来源和企业范围一致，页面不能改到另一公司。
func (e *entrySession) issueCompany(x *api.PersonnelDraftData, q *api.PersonnelIssueTerms) (string, error) {
	company := firstText(x.GetEmployerKey(), q.GetCompany(), e.company)
	if company == "" || company != e.company {
		return "", roles.ErrConflict
	}
	return company, nil
}

// issueRelation 原稿使用自然语言关系，正式规则只接受固定代码。
func issueRelation(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "FULL", "FULL_TIME", "全职":
		return "FULL", nil
	case "PART_TIME", "PART", "兼职":
		return "PART_TIME", nil
	case "INTERN", "实习":
		return "INTERN", nil
	case "LABOR", "劳务":
		return "LABOR", nil
	default:
		return "", roles.ErrInvalid
	}
}

// issuePost 只取当天有效且未被替代的岗位，公司与门店不得由页面拼接。
func (e *entrySession) issuePost(v per.EntryTerms, day time.Time) (*ent.HcmPerPostVersion, error) {
	row, err := e.Tx.HcmPerPostVersion.Query().Where(post.TenantID(int64(e.Actor.TenantID)), post.BookID(e.Actor.BookID),
		post.EmployerKey(v.Company), post.OrgID(int64(v.Store)), post.PositionKey(v.Position), post.ReplacedByIsNil(),
		post.ValidFromLTE(day), post.Or(post.ValidUntilIsNil(), post.ValidUntilGT(day))).Only(e.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	return row, err
}

// issueSupervisor 只在当日唯一建议上级时自动带出，页面指定不同人员必须拒绝。
func (e *entrySession) issueSupervisor(post *ent.HcmPerPostVersion, b issueBase, subject, chosen string) (perstore.Supervisor, string, error) {
	id, err := e.issuePersonID(subject)
	if err != nil {
		return perstore.Supervisor{}, "", err
	}
	choice, err := e.supervisorChoice(chosen, post, b.Day)
	if err != nil {
		return perstore.Supervisor{}, "", fmt.Errorf("choice: %w", err)
	}
	sup, err := e.supervisorAt(post, choice, b.Day, id)
	if err != nil {
		return perstore.Supervisor{}, "", fmt.Errorf("at: %w", err)
	}
	return e.supervisorKey(sup, chosen)
}

// supervisorAt 使用授权组织和当日岗位取唯一上级。
func (e *entrySession) supervisorAt(post *ent.HcmPerPostVersion, choice perstore.Supervisor, day time.Time, subject int64) (perstore.Supervisor, error) {
	store, err := parseStore(e.store)
	if err != nil {
		return perstore.Supervisor{}, err
	}
	lookup := perstore.Lookup{Tenant: int64(e.Actor.TenantID), Book: e.Actor.BookID, Store: e.store, Day: day}
	return lookup.SupervisorAt(e.ctx, e.Tx.Client(), perstore.SupervisorRequest{Post: post.ID, Subject: subject, Units: []int64{int64(store)}, Choice: choice})
}

// supervisorKey 回读实际上级人员键，人工指定不同人员必须拒绝。
func (e *entrySession) supervisorKey(sup perstore.Supervisor, chosen string) (perstore.Supervisor, string, error) {
	row, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.ID(sup.Person)).Only(e.ctx)
	if err != nil {
		return perstore.Supervisor{}, "", err
	}
	if chosen != "" && chosen != row.PersonKey {
		return perstore.Supervisor{}, "", roles.ErrConflict
	}
	return sup, row.PersonKey, nil
}

// supervisorChoice 人工指定时按人员、当日工作和任职段组成冻结选择。
func (e *entrySession) supervisorChoice(chosen string, post *ent.HcmPerPostVersion, day time.Time) (perstore.Supervisor, error) {
	// 未指定上级时由岗位当天建议产生。
	if chosen == "" {
		return perstore.Supervisor{}, nil
	}
	// 指定上级必须同时具备有效工作和工作地主段。
	p, err := e.choosePerson(chosen)
	if err != nil {
		return perstore.Supervisor{}, err
	}
	job, err := e.chooseJob(p, post, day)
	if err != nil {
		return perstore.Supervisor{}, err
	}
	seg, err := e.chooseSegment(job, post, day)
	if err != nil {
		return perstore.Supervisor{}, err
	}
	return perstore.Supervisor{Person: p.ID, Employment: job.ID, Segment: seg.ID, Post: post.ID}, nil
}

// choosePerson 只接受当前有效且未归并的自然人。
func (e *entrySession) choosePerson(chosen string) (*ent.HcmPerPerson, error) {
	p, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.PersonKey(chosen), person.State("ACTIVE"),
		person.CanonicalIDIsNil()).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return p, nil
}

// chooseJob 只接受当日有效且属于该雇主的唯一工作。
func (e *entrySession) chooseJob(p *ent.HcmPerPerson, post *ent.HcmPerPostVersion, day time.Time) (*ent.HcmPerEmployment, error) {
	job, err := e.Tx.HcmPerEmployment.Query().Where(employment.PersonID(p.ID), employment.EmployerKey(post.EmployerKey), employment.ValidFromLTE(day),
		employment.Or(employment.ValidUntilIsNil(), employment.ValidUntilGT(day))).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return job, nil
}

// chooseSegment 只接受该岗位、组织和工作地的当前主段。
func (e *entrySession) chooseSegment(job *ent.HcmPerEmployment, post *ent.HcmPerPostVersion, day time.Time) (*ent.HcmPerSegment, error) {
	seg, err := e.Tx.HcmPerSegment.Query().Where(segment.EmploymentID(job.ID), segment.OrgID(int64(post.OrgID)), segment.PositionKey(post.PositionKey),
		segment.WorksiteKey(post.LocationKey), segment.Kind("PRIMARY"), segment.ValidFromLTE(day),
		segment.Or(segment.ValidUntilIsNil(), segment.ValidUntilGT(day))).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return seg, nil
}

// issuePersonID 未建档主体没有可排除的人员标识。
func (e *entrySession) issuePersonID(subject string) (int64, error) {
	id, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.PersonKey(subject), person.State("ACTIVE"),
		person.CanonicalIDIsNil()).OnlyID(e.ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	return id, err
}

// issueResolve 已核岗位、上级和业务日。
type issueResolve struct {
	Entry   per.EntryTerms         // 发单安排
	Post    *ent.HcmPerPostVersion // 当天岗位
	Sup     perstore.Supervisor    // 唯一上级
	Key     string                 // 上级人员键
	Subject string                 // 本次登记主体
	Day     time.Time              // 业务日
}

// resolveIssueTerms 岗位带出的部门、地点和上级必须与工资组、金额共同通过正式规则。
func (e *entrySession) resolveIssueTerms(r issueResolve) (issuePlanTerms, error) {
	duty, err := e.issueDuty(r)
	if err != nil {
		return issuePlanTerms{}, err
	}
	issue, arr, err := e.arrangeIssue(r, duty)
	if err != nil {
		return issuePlanTerms{}, err
	}
	return e.offerIssue(r, issue, arr, duty)
}

// arrangeIssue 门店、岗位、主体和上级段共同还原核准部门与地点。
func (e *entrySession) arrangeIssue(r issueResolve, duty *perstore.DutyFacts) (per.IssueTerms, per.EntryArrangement, error) {
	issue := issueFromResolve(r, duty)
	pos := data.IssuePosition{Tenant: int64(e.Actor.TenantID), Book: e.Actor.BookID, Store: int64(r.Entry.Store), Post: r.Post.ID,
		Subject: r.Subject, Segments: []int64{r.Sup.Segment}}
	arr, err := pos.Arrange(e.ctx, e.Tx, issue)
	if err != nil {
		return per.IssueTerms{}, per.EntryArrangement{}, err
	}
	return issue, arr, nil
}

// offerIssue 只有岗位实际带出的上级和职责才能进入报价规则。
func (e *entrySession) offerIssue(r issueResolve, issue per.IssueTerms, arr per.EntryArrangement, duty *perstore.DutyFacts) (issuePlanTerms, error) {
	entry := r.Entry
	entry.Supervisor = arr.Supervisor
	catalog := per.EntryCatalog{Company: entry.Company, Store: entry.Store, Position: entry.Position, Department: arr.Department,
		Worksite: arr.Location, Eligible: []string{arr.Supervisor}, CanExempt: entry.Employment == "LABOR", PayGroup: entry.PayGroup,
		Currency: duty.Currency, Unit: duty.Unit}
	offer, err := entry.Resolve(catalog)
	if err != nil {
		return issuePlanTerms{}, err
	}
	return issuePlanTerms{Entry: entry, Issue: issue, Offer: offer, Catalog: catalog}, nil
}

// issueDuty 工资组、币种和单位按当日有效职责取得。
func (e *entrySession) issueDuty(r issueResolve) (*perstore.DutyFacts, error) {
	lookup := perstore.Lookup{Tenant: int64(e.Actor.TenantID), Book: e.Actor.BookID, Store: e.store, Day: r.Day}
	return lookup.Duty(e.ctx, e.Tx.Client(), perstore.DutyRequest{Company: r.Entry.Company, Group: r.Entry.PayGroup})
}

// issueFromResolve 正式岗位核验使用完整关系码和核准职责。
func issueFromResolve(r issueResolve, duty *perstore.DutyFacts) per.IssueTerms {
	return per.IssueTerms{Arrangement: per.EntryArrangement{Company: r.Entry.Company, Store: strconv.FormatUint(uint64(r.Entry.Store), 10),
		Position: r.Entry.Position, Relation: issueRelationValue(r.Entry.Employment), Start: r.Entry.Start, TrialUntil: r.Entry.ProbationEnd,
		PayAmount: r.Entry.Amount, Supervisor: r.Key}, PayGroup: r.Entry.PayGroup, Currency: duty.Currency, Unit: duty.Unit,
		NoTrial: r.Entry.NoProbation, Capacity: r.Entry.Seat, Reason: r.Entry.ExemptReason}
}

// issueRelationValue IssueTerms 保留完整关系码，EntryTerms 使用发单规则码。
func issueRelationValue(kind string) string {
	if kind == "FULL" {
		return "FULL_TIME"
	}
	return kind
}

// firstText 只取第一个非空文本，不拼接两个来源。
func firstText(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// issueWritable 本人只填写经当前正式矩阵允许的字段，安排和工资始终只读。
func (e *entrySession) issueWritable(store uint32) ([]string, error) {
	f, err := perstore.LoadFieldVersions(e.ctx, e.Tx.Client(), int64(e.Actor.TenantID), []string{e.company})
	if err != nil {
		return nil, err
	}
	policy, ok := f.Resolve(e.company, int64(store))
	// 没有公司基线时关闭本人填写，不越权猜测字段。
	if !ok {
		return nil, nil
	}
	fields := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo"}
	var out []string
	for _, field := range fields {
		if policy.Matrix.Allows("selfFill", field, true) {
			out = append(out, field)
		}
	}
	return out, nil
}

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
	Entry per.EntryTerms
	Issue per.IssueTerms
	Offer per.EntryOffer
}

// issueTerms 先按原稿还原安排，再按当天岗位、工资组和唯一上级解析。
func (e *entrySession) issueTerms(in *api.PersonnelIssueRequest, d entryRecord, subject string) (issuePlanTerms, error) {
	entry, err := e.issueEntryTerms(in, d)
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("entryTerms: %w", err)
	}
	day, err := time.Parse(time.DateOnly, entry.Start)
	if err != nil {
		return issuePlanTerms{}, roles.ErrInvalid
	}
	p, err := e.issuePost(entry, day)
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("post: %w", err)
	}
	sup, key, err := e.issueSupervisor(p, day, subject, entry.Supervisor)
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("supervisor: %w", err)
	}
	out, err := e.resolveIssueTerms(entry, p, sup, key, subject, day)
	if err != nil {
		return issuePlanTerms{}, fmt.Errorf("resolve: %w", err)
	}
	return out, nil
}

// issueEntryTerms 原稿已有安排不得被页面改写，缺项才取本次发单输入。
func (e *entrySession) issueEntryTerms(in *api.PersonnelIssueRequest, d entryRecord) (per.EntryTerms, error) {
	q := in.GetTerms()
	x := d.body.Data
	company, err := e.issueCompany(x, q)
	if err != nil {
		return per.EntryTerms{}, err
	}
	store, err := parseStore(e.store)
	if err != nil {
		return per.EntryTerms{}, err
	}
	position := firstText(x.GetPositionKey(), q.GetPosition())
	start := firstText(x.GetArrivalDate(), q.GetStart())
	group := firstText(x.GetPayGroup(), q.GetPayGroup())
	relation, err := issueRelation(firstText(x.GetRelation(), q.GetEmployment()))
	if err != nil {
		return per.EntryTerms{}, err
	}
	seat := q.GetSeat()
	if seat == "" {
		seat = "COUNT"
	}
	return per.EntryTerms{Company: company, Store: store, Position: position, Start: start, Employment: relation,
		ProbationEnd: q.GetProbationEnd(), NoProbation: q.GetNoProbation(), Supervisor: q.GetSupervisor(), Seat: seat,
		ExemptReason: q.GetExemptReason(), PayGroup: group, Amount: q.GetAmount()}, nil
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
func (e *entrySession) issueSupervisor(post *ent.HcmPerPostVersion, day time.Time, subject, chosen string) (perstore.Supervisor, string, error) {
	id, err := e.issuePersonID(subject)
	if err != nil {
		return perstore.Supervisor{}, "", err
	}
	choice, err := e.supervisorChoice(chosen, post, day)
	if err != nil {
		return perstore.Supervisor{}, "", fmt.Errorf("choice: %w", err)
	}
	store, err := parseStore(e.store)
	if err != nil {
		return perstore.Supervisor{}, "", err
	}
	lookup := perstore.Lookup{Tenant: int64(e.Actor.TenantID), Book: e.Actor.BookID, Store: e.store, Day: day}
	sup, err := lookup.SupervisorAt(e.ctx, e.Tx.Client(), perstore.SupervisorRequest{Post: post.ID, Subject: id, Units: []int64{int64(store)}, Choice: choice})
	if err != nil {
		return perstore.Supervisor{}, "", fmt.Errorf("at: %w", err)
	}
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
	if chosen == "" {
		return perstore.Supervisor{}, nil
	}
	p, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.PersonKey(chosen), person.State("ACTIVE"),
		person.CanonicalIDIsNil()).Only(e.ctx)
	if ent.IsNotFound(err) {
		return perstore.Supervisor{}, roles.ErrConflict
	}
	if err != nil {
		return perstore.Supervisor{}, err
	}
	job, err := e.Tx.HcmPerEmployment.Query().Where(employment.PersonID(p.ID), employment.EmployerKey(post.EmployerKey), employment.ValidFromLTE(day),
		employment.Or(employment.ValidUntilIsNil(), employment.ValidUntilGT(day))).Only(e.ctx)
	if err != nil {
		return perstore.Supervisor{}, roles.ErrConflict
	}
	seg, err := e.Tx.HcmPerSegment.Query().Where(segment.EmploymentID(job.ID), segment.OrgID(int64(post.OrgID)), segment.PositionKey(post.PositionKey),
		segment.WorksiteKey(post.LocationKey), segment.Kind("PRIMARY"), segment.ValidFromLTE(day), segment.Or(segment.ValidUntilIsNil(), segment.ValidUntilGT(day))).Only(e.ctx)
	if err != nil {
		return perstore.Supervisor{}, roles.ErrConflict
	}
	return perstore.Supervisor{Person: p.ID, Employment: job.ID, Segment: seg.ID, Post: post.ID}, nil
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

// resolveIssueTerms 岗位带出的部门、地点和上级必须与工资组、金额共同通过正式规则。
func (e *entrySession) resolveIssueTerms(entry per.EntryTerms, p *ent.HcmPerPostVersion, sup perstore.Supervisor, key, subject string, day time.Time) (issuePlanTerms, error) {
	lookup := perstore.Lookup{Tenant: int64(e.Actor.TenantID), Book: e.Actor.BookID, Store: e.store, Day: day}
	duty, err := lookup.Duty(e.ctx, e.Tx.Client(), perstore.DutyRequest{Company: entry.Company, Group: entry.PayGroup})
	if err != nil {
		return issuePlanTerms{}, err
	}
	issue := per.IssueTerms{Arrangement: per.EntryArrangement{Company: entry.Company, Store: strconv.FormatUint(uint64(entry.Store), 10),
		Position: entry.Position, Relation: issueRelationValue(entry.Employment), Start: entry.Start, TrialUntil: entry.ProbationEnd,
		PayAmount: entry.Amount, Supervisor: key}, PayGroup: entry.PayGroup, Currency: duty.Currency, Unit: duty.Unit,
		NoTrial: entry.NoProbation, Capacity: entry.Seat, Reason: entry.ExemptReason}
	pos := data.IssuePosition{Tenant: int64(e.Actor.TenantID), Book: e.Actor.BookID, Store: int64(entry.Store), Post: p.ID, Subject: subject, Segments: []int64{sup.Segment}}
	arr, err := pos.Arrange(e.ctx, e.Tx, issue)
	if err != nil {
		return issuePlanTerms{}, err
	}
	entry.Supervisor = arr.Supervisor
	catalog := per.EntryCatalog{Company: entry.Company, Store: entry.Store, Position: entry.Position, Department: arr.Department,
		Worksite: arr.Location, Eligible: []string{arr.Supervisor}, CanExempt: entry.Employment == "LABOR", PayGroup: entry.PayGroup,
		Currency: duty.Currency, Unit: duty.Unit}
	offer, err := entry.Resolve(catalog)
	if err != nil {
		return issuePlanTerms{}, err
	}
	return issuePlanTerms{Entry: entry, Issue: issue, Offer: offer}, nil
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

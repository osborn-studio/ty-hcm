// 直接发起入职的登记、安排与岗位原件共同构成审批依据，不从批准文件目录推导资料。
package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// issuedDigest 首次受理装入原件，执行时再按同一版本计算，不累计审批过程里办理稿的版本变动。
func (t *approvalTicket) issuedDigest(version int64) (string, error) {
	if t.owners == nil || !t.matchesDocket(t.owners.docket) || t.body.Term != nil || t.body.History != nil {
		return "", ErrConflict
	}
	d := t.owners.docket
	reg, err := t.issuedRegistration(d)
	if err != nil {
		return "", err
	}
	// 许可、核验、保留期与本单版本在同一事务确认。
	a, err := t.issuedTerms(d)
	if err != nil {
		return "", err
	}
	// 上级、工资组合和岗位必须仍与原件相符。
	if err = t.issuedFacts(d, reg, a); err != nil {
		return "", err
	}
	return orgDigest(t.Value.Owner, t.row.ID, version, t.fixed.row.ID, t.fixed.rule, t.body.entryPayload, t.body.SourceSystem, t.seat), nil
}

// issuedRegistration 原办理号和已核实本人不可跨公司或跨修订借用。
func (t *approvalTicket) issuedRegistration(d *ent.HcmPerDocket) (*ent.HcmPerRegistration, error) {
	reg, err := t.Tx.HcmPerRegistration.Query().Where(g.TenantID(d.TenantID), g.IssueBookID(d.BookID), g.CaseID(d.CaseID),
		g.CompanyKey(d.CompanyKey), g.SubjectKey(d.SubjectKey), g.State("VERIFIED"), g.AliasIDIsNil(), g.VerifiedRefNotNil()).ForShare().Only(t.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if valueOf(reg.VerifiedRef) == "" || reg.SubjectKey == reg.RegKey || reg.Version <= 0 {
		return nil, ErrConflict
	}
	return reg, nil
}

// issuedTerms 缺资料服务时保持不可用，不能落回旧附件。
func (t *approvalTicket) issuedTerms(d *ent.HcmPerDocket) (per.IssueTerms, error) {
	store := t.capacityStore()
	if err := store.EntryMaterials(d.TenantID, "OFFER", "ASSET"); err != nil {
		return per.IssueTerms{}, err
	}
	if err := t.issuedMaterials(d); err != nil {
		return per.IssueTerms{}, err
	}
	q := data.EntryCapacity{Doc: d, Offer: t.body.Issued.Offer}
	if err := q.CheckShared(t.ctx, t.Tx, t.Now); err != nil {
		return per.IssueTerms{}, err
	}
	return q.Approved(t.ctx, t.Tx, store)
}

// issuedMaterials 当前修订须有已签声明或本代代录事实，七项原件沿用统一核实服务。
func (t *approvalTicket) issuedMaterials(d *ent.HcmPerDocket) error {
	var f data.FormContent
	if json.Unmarshal(d.Form, &f) != nil || f.Revision != d.RevisionID || f.Offer != t.body.Issued.Offer || len(f.Returns) > 0 {
		return ErrConflict
	}
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo"} {
		if f.Fields[key].Ref <= 0 || f.Fields[key].Edition <= 0 {
			return ErrConflict
		}
	}
	if err := t.issuedDeclaration(d, f); err != nil {
		return err
	}
	return t.issuedOriginals(d)
}

// issuedOriginals 只限当前单据，不使用页面或上次核验结果。
func (t *approvalTicket) issuedOriginals(d *ent.HcmPerDocket) error {
	if t.approvalViews == nil {
		return data.ErrPERDependency
	}
	q := ApprovalRevisions{Tenant: d.TenantID, Book: d.BookID, IDs: []int64{d.RevisionID}}
	rows, err := t.approvalViews.CompleteOriginals(t.ctx, t.Tx, q)
	if err != nil {
		return err
	}
	if !rows[d.RevisionID] {
		return ErrConflict
	}
	return nil
}

// issuedDeclaration 本人声明和实际代录分开取证，不能用旧版本或无关回执代替。
func (t *approvalTicket) issuedDeclaration(d *ent.HcmPerDocket, f data.FormContent) error {
	query := t.Tx.HcmPerEvidence.Query().Where(h.TenantID(d.TenantID), h.BookID(d.BookID), h.RevisionID(d.RevisionID))
	switch d.FillMode {
	case "SELF":
		if f.Truth <= 0 {
			return ErrConflict
		}
		query.Where(h.ID(f.Truth), h.ActorKey(d.SubjectKey), h.PrincipalKeyIsNil(), h.EventKeyNotIn("PROXY_SAVE", "PROXY_SUBMIT", "ENTRY_REVISE"))
	// 实际代录人和代录原因按本次承担的办理责任确定。
	case "PROXY":
		if err := t.issuedProxy(d, f, query); err != nil {
			return err
		}
	default:
		return ErrConflict
	}
	found, err := query.Exist(t.ctx)
	if err == nil && !found {
		return ErrConflict
	}
	return err
}

// issuedProxy 送核时要求本代经办人亲自签署，接手到岗还要复核原代录人的留存签名。
func (t *approvalTicket) issuedProxy(d *ent.HcmPerDocket, f data.FormContent, query *ent.HcmPerEvidenceQuery) error {
	if f.Reason <= 0 || f.ProxyBy <= 0 || f.ProxyAt == nil {
		return ErrConflict
	}
	proof, err := perstore.ProxyStatus(t.ctx, t.Tx, d)
	if err != nil {
		return err
	}
	query.Where(h.EventKey("PROXY_SUBMIT"), h.ActorKey(proof.Clerk))
	if d.Stage != "ARRIVAL" || d.OwnerEpoch <= 1 {
		query.Where(h.BindingID(d.OwnerBindingID), h.MemberID(d.OwnerMember))
	}
	return nil
}

// issuedFacts 以同一账套的入职日复核责任与工资。主岗无原止日，不用短期政策覆盖后续期间。
func (t *approvalTicket) issuedFacts(d *ent.HcmPerDocket, reg *ent.HcmPerRegistration, a per.IssueTerms) error {
	q := perstore.Lookup{Tenant: d.TenantID, Book: d.BookID, Store: t.body.Store, Day: t.day}
	pay, err := q.Duty(t.ctx, t.Tx.Client(), perstore.DutyRequest{Company: d.CompanyKey, Group: a.PayGroup})
	if err != nil {
		return err
	}
	if pay.Worksite != a.Arrangement.Location || pay.Currency != a.Currency || pay.Unit != a.Unit || pay.Zone != t.team.Book.TimeZone {
		return ErrConflict
	}
	if pay.Duty.ValidUntil != nil || pay.Payroll.ValidUntil != nil {
		return perstore.ErrDutyMissing
	}
	// 工作用到的岗位和部门同样必须来自当天在用的正式版本。
	post, err := t.issuedPost(d, a)
	if err != nil {
		return err
	}
	refs := issuedEntry{Offer: t.body.Issued.Offer, Post: post.ID, Duty: pay.Duty.ID, Payroll: pay.Payroll.ID}
	if err = t.installIssued(reg, refs, a, post.QuotaKey); err != nil {
		return err
	}
	return t.checkSubmission(d)
}

// issuedPost 先按核准门店及岗位定位，实际可选上级由原发单选择再查有效任职。
func (t *approvalTicket) issuedPost(d *ent.HcmPerDocket, a per.IssueTerms) (*ent.HcmPerPostVersion, error) {
	p := a.Arrangement
	row, err := t.Tx.HcmPerPostVersion.Query().Where(v.TenantID(d.TenantID), v.BookID(d.BookID), v.OrgID(d.OrgID), v.CompanyKey(d.CompanyKey),
		v.EmployerKey(d.CompanyKey), v.PositionKey(p.Position), v.ReplacedByIsNil(), v.ValidFromLTE(t.day), v.Or(v.ValidUntilIsNil(), v.ValidUntilGT(t.day))).ForShare().Only(t.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	ids, err := t.issuedSupervisor(d, p.Supervisor)
	if err != nil {
		return nil, err
	}
	// 发单岗位核准原有的组织、名册期限和上级任职检查一并生效。
	pos := data.IssuePosition{Tenant: d.TenantID, Book: d.BookID, Store: d.OrgID, Post: row.ID, Subject: d.SubjectKey, Segments: ids}
	checked, err := pos.Arrange(t.ctx, t.Tx, a)
	if err != nil || checked.Department != p.Department || checked.Location != p.Location || checked.Supervisor != p.Supervisor {
		return nil, ErrConflict
	}
	return row, nil
}

// issuedSupervisor 仅按原单已经选定的上级查任职，不新增候选或扩大经办范围。
func (t *approvalTicket) issuedSupervisor(d *ent.HcmPerDocket, key string) ([]int64, error) {
	id, err := t.Tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.PersonKey(key), p.State("ACTIVE"), p.CanonicalIDIsNil()).OnlyID(t.ctx)
	if ent.IsNotFound(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if id == valueOf(d.PersonID) || key == d.SubjectKey {
		return nil, ErrConflict
	}
	// 只核实生效的工作，重新校验任职日和实际归属。
	jobs, err := t.Tx.HcmPerEmployment.Query().Where(e.TenantID(d.TenantID), e.PersonID(id), e.ValidFromLTE(t.day),
		e.Or(e.ValidUntilIsNil(), e.ValidUntilGT(t.day))).IDs(t.ctx)
	if err != nil {
		return nil, err
	}
	return t.Tx.HcmPerSegment.Query().Where(s.TenantID(d.TenantID), s.EmploymentIDIn(jobs...), s.ReplacedByIsNil(),
		s.ValidFromLTE(t.day), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(t.day))).IDs(t.ctx)
}

// installIssued 不写工资原值，工号由送审预留和到岗实发决定。
func (t *approvalTicket) installIssued(reg *ent.HcmPerRegistration, refs issuedEntry, a per.IssueTerms, quota string) error {
	old := t.body.entryPayload
	p := a.Arrangement
	k := "ENTRY-" + fmt.Sprint(t.record.ID)
	d := &api.PersonnelDraftData{EmployerKey: &p.Company, ArrivalDate: &p.Start, Relation: &p.Relation, WorksiteKey: &p.Location, PositionKey: &p.Position,
		PayGroup: &a.PayGroup, QuotaKey: &quota, OccupancyKey: &k}
	r := t.owners.docket
	body := entryPayload{Issued: &refs, Owner: old.Owner, Store: old.Store, Object: old.Object, Key: reg.RegKey, Version: fmt.Sprint(reg.Version),
		Digest: orgDigest(r.Form, r.BasisDigest, reg.BodyDigest, reg.ScopeDigest), Segment: k, Data: d}
	// 非草稿只复算原冻结依据，不允许顺带改变已批准版本。
	if t.row.ApprovalState != "DRAFT" && (orgDigest(old) != orgDigest(body) || t.body.SourceSystem != "PER") {
		return ErrConflict
	}
	t.body.entryPayload, t.body.SourceSystem = body, "PER"
	t.seat = t.issuedSeat(a.Capacity == "EXEMPT")
	if t.docketBasis != nil {
		t.docketBasis.Source = t.docketProof(r).Source
	}
	return nil
}

// issuedSeat 实际单位由整单 Reserve 按在用额度选择，免占只保留核准引用。
func (t *approvalTicket) issuedSeat(exempt bool) perstore.SeatProof {
	p := t.body
	hold := !exempt
	seat := perstore.SeatProof{Book: fmt.Sprint(t.row.BookID), Company: t.record.CompanyKey, Store: p.Store, Source: p.Key, Version: p.Version, Segment: p.Segment,
		Arrival: p.Data.GetArrivalDate(), Quota: p.Data.GetQuotaKey(), Share: p.Segment, Amount: "1", Reserve: &hold}
	if exempt {
		seat.ExemptOffer = p.Issued.Offer
	}
	return seat
}

// 发单前在本事务复核原稿、已核登记和实际账号归属，任何缺项都退回待发起。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
)

// planIssue 原稿版本、登记主体和实际安排必须来自同一次授权快照。
func (e *entrySession) planIssue(s SelfAccess, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	if err := e.authorize(s); err != nil {
		return nil, err
	}
	b, err := e.draftBuild(in)
	if err != nil {
		return nil, err
	}
	return e.draftPlan(in, b)
}

// draftBuild 在同一只读事务复核原稿、登记和安排。
func (e *entrySession) draftBuild(in *api.PersonnelIssueRequest) (*draftBuild, error) {
	// 先锁定当前修订和版本。
	d, err := e.currentEntry(in.GetDraft().GetRevisionId())
	if err != nil {
		return nil, err
	}
	// 来源、主体和版本必须与本次草稿一致。
	if err = e.checkIssueDraft(d, in); err != nil {
		return nil, err
	}
	// 登记行只按原单和已核主体查找。
	g, err := e.issueRegistrationEntry(in, d.row.CaseID)
	if err != nil {
		return nil, err
	}
	// 安排从原稿还原，不信任页面新增值。
	t, err := e.issueTerms(in, d, g.Subject)
	if err != nil {
		return nil, err
	}
	return &draftBuild{Record: d, Registration: g, Terms: t}, nil
}

// draftPlan 代录原因和新旧原稿由同一规则确定。
func (e *entrySession) draftPlan(in *api.PersonnelIssueRequest, b *draftBuild) (*EntryIssuePlan, error) {
	v, err := e.issueFromDraft(in, b.Record, b.Registration, b.Terms)
	if err != nil {
		return nil, err
	}
	proxy, ok := IssueProxy{Kind: in.GetProxyKind(), Detail: in.GetProxyDetail()}.normal(in.GetMode())
	if !ok {
		return nil, roles.ErrInvalid
	}
	return &EntryIssuePlan{Source: in.GetDraft(), Issue: v, Offer: b.Terms.Offer, Catalog: b.Terms.Catalog, Proxy: proxy,
		Tenant: int64(v.Registration.Tenant), Login: v.Registration.Login, Digest: issueDigest(in)}, nil
}

// draftBuild 原稿、登记和安排的同一快照。
type draftBuild struct {
	Record       entryRecord            // 当前修订
	Registration data.EntryRegistration // 已核登记
	Terms        issuePlanTerms         // 已核安排
}

// checkIssueDraft 页面版本与当前修订必须一致，已发起稿只允许同一命令回查。
func (e *entrySession) checkIssueDraft(d entryRecord, in *api.PersonnelIssueRequest) error {
	q := in.GetDraft()
	if d.row.ApprovalState != "DRAFT" || d.body.Data == nil {
		return roles.ErrConflict
	}
	if q.GetExpectedVersion() != fmt.Sprint(d.row.Version) || q.GetRevisionNo() != fmt.Sprint(d.row.RevisionNo) {
		return roles.ErrConflict
	}
	return nil
}

// issueRegistration 已核登记必须属于本公司、本账套和本原单，预发号才允许创建。
func (e *entrySession) issueRegistrationEntry(in *api.PersonnelIssueRequest, caseID int64) (data.EntryRegistration, error) {
	a := e.access.q
	row, err := e.Tx.HcmPerRegistration.Query().Where(reg.TenantID(a.Tenant), reg.IssueBookID(a.Book), reg.RegKey(in.GetRegistration())).Only(e.ctx)
	if ent.IsNotFound(err) {
		return e.newRegistration(in), nil
	}
	if err != nil || row.State != "VERIFIED" && row.State != "ISSUED" || row.CompanyKey == nil || *row.CompanyKey != e.company ||
		row.SubjectKey == "" || row.AliasID != nil || row.CaseID != nil && caseID != 0 && *row.CaseID != caseID || row.VerifiedRef == nil || row.BodyDigest == nil {
		return data.EntryRegistration{}, roles.ErrConflict
	}
	// 直接发起重放沿用已占用原单，首次发起仍为零。
	occupied := caseID
	if row.CaseID != nil {
		occupied = *row.CaseID
	}
	return data.EntryRegistration{Case: occupied, Tenant: uint32(a.Tenant), Book: a.Book, Issuer: e.owner.MemberID, Company: e.company, Key: row.RegKey,
		Subject: row.SubjectKey, VerifiedRef: *row.VerifiedRef, BodyDigest: *row.BodyDigest, ScopeDigest: row.ScopeDigest,
		Login: in.GetLogin(), Name: in.GetName(), At: e.Now}, nil
}

// newRegistration 人工来源没有预发号，主体只由本次原人和登记号确定。
func (e *entrySession) newRegistration(in *api.PersonnelIssueRequest) data.EntryRegistration {
	key := in.GetRegistration()
	return data.EntryRegistration{Tenant: e.Actor.TenantID, Book: e.Actor.BookID, Issuer: e.owner.MemberID, Company: e.company, Key: key,
		Subject:     orgDigest("PER_ENTRY_SUBJECT", e.Actor.TenantID, key),
		VerifiedRef: fmt.Sprintf("source:%s:%s", e.input.SourceKey, e.input.SourceVersion),
		BodyDigest:  orgDigest("PER_ENTRY_BODY", e.digest, key, in.GetLogin(), in.GetName()),
		ScopeDigest: orgDigest("PER_ENTRY_SCOPE", e.digest, e.store, e.company, key), Login: in.GetLogin(), Name: in.GetName(), At: e.Now}
}

// issueFromDraft 复用原稿当前版本和办理稿版本，已发起稿仍允许同一命令回查。
func (e *entrySession) issueFromDraft(in *api.PersonnelIssueRequest, d entryRecord, g data.EntryRegistration, t issuePlanTerms) (data.EntryIssue, error) {
	// 门店只来自授权快照。
	store, err := parseStore(e.store)
	if err != nil {
		return data.EntryIssue{}, err
	}
	// 已有办理稿只作为同一命令重放依据。
	dv, err := e.docketVersion(d.row.CaseID, d.row.ID)
	if err != nil {
		return data.EntryIssue{}, err
	}
	// 受理标识和时刻由当前锁内身份产生。
	g.Case, g.Tenant, g.Book, g.Issuer, g.At = d.row.CaseID, e.Actor.TenantID, e.Actor.BookID, e.owner.MemberID, e.Now
	// 已有自然人只能沿用原账号。
	if err = e.attachOwner(&g); err != nil {
		return data.EntryIssue{}, err
	}
	w, err := e.issueWritable(store)
	if err != nil {
		return data.EntryIssue{}, err
	}
	return data.EntryIssue{Registration: g, Store: store, Revision: d.row.ID, Expected: d.row.Version, DocketVersion: dv,
		Start: t.Offer.Start, Mode: in.GetMode(), Writable: w}, nil
}

// docketVersion 未发起稿为零，已有办理稿只作重放依据，不能覆盖为第二次发单。
func (e *entrySession) docketVersion(caseID, revision int64) (int64, error) {
	row, err := e.Tx.HcmPerDocket.Query().Where(docket.TenantID(int64(e.Actor.TenantID)), docket.BookID(e.Actor.BookID),
		docket.CaseID(caseID), docket.RevisionID(revision)).Only(e.ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	if err != nil || row.Kind != "ENTRY" {
		return 0, roles.ErrConflict
	}
	return row.Version, nil
}

// attachOwner 已有自然人必须沿用当前绑定和账号，禁用原因不明时不能改为新开号。
func (e *entrySession) attachOwner(g *data.EntryRegistration) error {
	owner, err := e.issueOwner(g.Subject)
	if err != nil || owner == nil {
		return err
	}
	// 复用账号时姓名和登录名只取原账号，页面输入仅用于新开号。
	g.Owner, g.Login, g.Name = owner, "", ""
	return nil
}

// issueOwner 只按登记主体查当前有效主成员和绑定。
func (e *entrySession) issueOwner(subject string) (*data.EntryOwner, error) {
	p, err := e.activePerson(subject)
	if err != nil || p == nil {
		return nil, err
	}
	b, err := e.activeBinding(p.PersonKey)
	if err != nil {
		return nil, err
	}
	return e.ownerClock(b)
}

// activePerson 已归并或停用的人员不能作为本次账号归属。
func (e *entrySession) activePerson(subject string) (*ent.HcmPerPerson, error) {
	p, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.PersonKey(subject), person.State("ACTIVE"),
		person.CanonicalIDIsNil()).Only(e.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return p, err
}

// activeBinding 人员存在但缺少当前绑定视为冲突，不能改为新开号。
func (e *entrySession) activeBinding(subject string) (*ent.HcmPersonBinding, error) {
	b, err := e.Tx.HcmPersonBinding.Query().Where(binding.PersonKey(subject), binding.BoundAtLTE(e.Now), binding.EndedAtIsNil()).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return b, nil
}

// ownerClock 绑定、成员和企业代次全部就绪才允许复用账号。
func (e *entrySession) ownerClock(b *ent.HcmPersonBinding) (*data.EntryOwner, error) {
	member, err := e.Tx.Membership.Query().Where(membership.UserID(uint32(b.UserID)), membership.TenantID(e.Actor.TenantID),
		membership.IsPrimary(true), membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil()).OnlyID(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	epoch, err := e.Tx.HcmAccountEpoch.Query().Where(epoch.ID(int64(b.UserID))).Only(e.ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return &data.EntryOwner{User: uint32(b.UserID), Member: uint32(member), Binding: b.ID, Epoch: epoch.Version}, nil
}

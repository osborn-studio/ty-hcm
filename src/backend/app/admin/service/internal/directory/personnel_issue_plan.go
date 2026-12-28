// 发单前在本事务复核原稿、已核登记和实际账号归属，任何缺项都退回待发起。
package directory

import (
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// planIssue 原稿版本、登记主体和实际安排必须来自同一次授权快照。
func (e *entrySession) planIssue(s SelfAccess, in *api.PersonnelIssueRequest, intent string) (*EntryIssuePlan, error) {
	if err := e.authorize(s); err != nil {
		return nil, err
	}
	b, err := e.draftBuild(in)
	if err != nil {
		return nil, err
	}
	return e.draftPlan(in, b, intent)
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
	// 先还原受理依据，旧号异义须在解释新安排之前拒绝。
	v, err := e.issueFromDraft(in, d, g)
	if err != nil {
		return nil, err
	}
	return &draftBuild{Record: d, Issue: v}, nil
}

// draftPlan 旧版请求先核对原受理，再按当前目录复核安排及代录原因。
func (e *entrySession) draftPlan(in *api.PersonnelIssueRequest, b *draftBuild, intent string) (*EntryIssuePlan, error) {
	v := b.Issue
	if intent == "" {
		intent = issueDigest(in)
	}
	// 异义须早于新安排的合法性检查返回。
	if err := e.checkDraftRetry(in, b, intent); err != nil {
		return nil, err
	}
	// 安排从原稿还原，不信任页面新增值。
	terms, err := e.issueTerms(in, b.Record, v.Registration.Subject)
	if err != nil {
		return nil, err
	}
	proxy, ok := IssueProxy{Kind: in.GetProxyKind(), Detail: in.GetProxyDetail()}.normal(in.GetMode())
	if !ok {
		return nil, roles.ErrInvalid
	}
	return &EntryIssuePlan{Rehire: e.access.rehireAccess, Source: in.GetDraft(), Issue: v, Offer: terms.Offer, Catalog: terms.Catalog, Proxy: proxy,
		Tenant: int64(v.Registration.Tenant), Login: v.Registration.Login, Digest: intent}, nil
}

// checkDraftRetry 只提前拒绝异义，最终回执仍由企业锁内的原单核权和命令查重决定。
func (e *entrySession) checkDraftRetry(in *api.PersonnelIssueRequest, b *draftBuild, intent string) error {
	if b.Issue.Expected == b.Record.row.Version {
		return nil
	}
	req := e.registrationRequest(b.Issue, intent)
	req.RequestKey = in.GetRequestId()
	_, err := e.prior(req)
	return entryEditError(err)
}

// draftBuild 原稿和受理依据来自同一快照。
type draftBuild struct {
	Record entryRecord     // 当前修订
	Issue  data.EntryIssue // 原登记及受理版本
}

// checkIssueDraft 页面版本与当前修订必须一致，已发起稿只允许同一命令回查。
func (e *entrySession) checkIssueDraft(d entryRecord, in *api.PersonnelIssueRequest) error {
	q := in.GetDraft()
	if d.row.ApprovalState != "DRAFT" || d.body.Data == nil || q.GetRevisionNo() != fmt.Sprint(d.row.RevisionNo) {
		return roles.ErrConflict
	}
	if q.GetExpectedVersion() == fmt.Sprint(d.row.Version) {
		return nil
	}
	// 已发草稿版本推进会改变当前版本，只有已有办理稿才允许原命令按旧版本回读。
	seen, err := per.RecordID(q.GetExpectedVersion())
	if err != nil || seen <= 0 || seen >= d.row.Version {
		return roles.ErrConflict
	}
	version, err := e.docketVersion(d.row.CaseID, d.row.ID)
	if err != nil || version == 0 {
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
	if err != nil || !e.verifiedRow(row, caseID) {
		return data.EntryRegistration{}, roles.ErrConflict
	}
	// 已核登记的正文与范围摘要必须和本次账号选择及来源一致。
	if err := e.checkEntryDigest(row, in); err != nil {
		return data.EntryRegistration{}, err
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

// verifiedRow 已核登记必须属于本公司和当前原单且未被归并占用。
func (e *entrySession) verifiedRow(row *ent.HcmPerRegistration, caseID int64) bool {
	if row.State != "VERIFIED" && row.State != "ISSUED" && row.State != "ACCEPTED" || row.CompanyKey == nil || *row.CompanyKey != e.company {
		return false
	}
	if row.SubjectKey == "" || row.AliasID != nil || row.VerifiedRef == nil || row.BodyDigest == nil {
		return false
	}
	return row.CaseID == nil || caseID == 0 || *row.CaseID == caseID
}

// checkEntryDigest 账号选择和来源变化不能沿用旧登记摘要。
func (e *entrySession) checkEntryDigest(row *ent.HcmPerRegistration, in *api.PersonnelIssueRequest) error {
	digests := e.entryDigests(row.RegKey, in.GetLogin(), in.GetName())
	if digests.Body != *row.BodyDigest || digests.Scope != row.ScopeDigest {
		return roles.ErrConflict
	}
	return nil
}

// entryDigests 按当前会话来源和门店生成登记规范摘要。
func (e *entrySession) entryDigests(key, login, name string) EntryRegistrationDigests {
	return NewEntryRegistrationDigests(EntryRegistrationDigestInput{
		Tenant: e.Actor.TenantID, Book: e.Actor.BookID, Company: e.company, Store: e.store,
		SourceKey: e.input.GetSourceKey(), SourceVersion: e.input.GetSourceVersion(), SourceDigest: e.digest,
		Key: key, Login: login, Name: name,
	})
}

// EntrySubject 手工发单与批量发单按企业和登记号确定同一个新人主体。
func EntrySubject(tenant int64, key string) string {
	return orgDigest("PER_ENTRY_SUBJECT", tenant, key)
}

// newRegistration 人工来源没有预发号，主体只由本次原人和登记号确定。
func (e *entrySession) newRegistration(in *api.PersonnelIssueRequest) data.EntryRegistration {
	key := in.GetRegistration()
	digests := e.entryDigests(key, in.GetLogin(), in.GetName())
	return data.EntryRegistration{Tenant: e.Actor.TenantID, Book: e.Actor.BookID, Issuer: e.owner.MemberID, Company: e.company, Key: key,
		Subject: EntrySubject(int64(e.Actor.TenantID), key), VerifiedRef: digests.VerifiedRef,
		BodyDigest: digests.Body, ScopeDigest: digests.Scope, Login: in.GetLogin(), Name: in.GetName(), At: e.Now}
}

// issueFromDraft 复用原稿当前版本和办理稿版本，已发起稿仍允许同一命令回查。
func (e *entrySession) issueFromDraft(in *api.PersonnelIssueRequest, d entryRecord, g data.EntryRegistration) (data.EntryIssue, error) {
	// 门店只来自授权快照。
	store, err := parseStore(e.store)
	if err != nil {
		return data.EntryIssue{}, err
	}
	// 已有办理稿只作为同一命令重放依据。
	expected, dv, err := e.issueVersions(d, in)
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
	return data.EntryIssue{Registration: g, Store: store, Revision: d.row.ID, Expected: expected, DocketVersion: dv,
		Binding: e.owner.BindingID, Start: firstText(d.body.Data.GetArrivalDate(), in.GetTerms().GetStart()), Mode: in.GetMode(), Writable: w}, nil
}

// issueVersions 首次取当前版本，重放按原请求及首次无办理稿版本回查。
func (e *entrySession) issueVersions(d entryRecord, in *api.PersonnelIssueRequest) (int64, int64, error) {
	dv, err := e.docketVersion(d.row.CaseID, d.row.ID)
	if err != nil {
		return 0, 0, err
	}
	expected := in.GetDraft().GetExpectedVersion()
	if expected != fmt.Sprint(d.row.Version) {
		dv = 0
	}
	version, err := per.RecordID(expected)
	if err != nil {
		return 0, 0, roles.ErrInvalid
	}
	return version, dv, nil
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

// subjectResolution 登记主体归并后的当前根、是否存在及企业归并链。
type subjectResolution struct {
	root     string            // 当前有效根或新登记主体
	existing bool              // 是否存在正式人员档案
	aliases  map[string]string // 已核准企业归并链
}

// attachOwner 已有自然人必须沿用归并后的当前绑定和账号，禁用原因不明时不能改为新开号。
func (e *entrySession) attachOwner(g *data.EntryRegistration) error {
	res, err := e.resolveSubject(g.Subject)
	if err != nil {
		return err
	}
	// 新主体没有正式档案时可新开户，已存在旧档必须找到唯一原账号。
	if !res.existing {
		return nil
	}
	owner, err := e.issueOwner(res.root, g.Subject, res.aliases)
	if err != nil || owner == nil {
		if err != nil {
			return err
		}
		return roles.ErrConflict
	}
	g.Subject = res.root
	g.Owner, g.Login, g.Name = owner, "", ""
	return nil
}

// resolveSubject 按已核准归并链把旧主体归到当前正常保留人。
func (e *entrySession) resolveSubject(subject string) (subjectResolution, error) {
	aliases, err := e.approvalAliases()
	if err != nil {
		return subjectResolution{}, err
	}
	root := perstore.PolicyPerson(subject, aliases)
	if root == "" {
		return subjectResolution{}, roles.ErrConflict
	}
	// 已归并旧键沿链找到保留人，目标必须是当前正常根。
	if root != subject {
		return e.activeRoot(root, aliases)
	}
	return e.plainSubject(subject, aliases)
}

// plainSubject 无归并键时只把尚未建档当作新主体，停用或旧档均拒绝。
func (e *entrySession) plainSubject(subject string, aliases map[string]string) (subjectResolution, error) {
	p, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.PersonKey(subject)).Only(e.ctx)
	if ent.IsNotFound(err) {
		return subjectResolution{root: subject, aliases: aliases}, nil
	}
	if err != nil {
		return subjectResolution{}, err
	}
	if p.State != "ACTIVE" || p.CanonicalID != nil {
		return subjectResolution{}, roles.ErrConflict
	}
	return subjectResolution{root: subject, existing: true, aliases: aliases}, nil
}

// activeRoot 只承认 ACTIVE 且没有后继指向的保留人。
func (e *entrySession) activeRoot(root string, aliases map[string]string) (subjectResolution, error) {
	_, err := e.Tx.HcmPerPerson.Query().Where(person.TenantID(int64(e.Actor.TenantID)), person.PersonKey(root),
		person.State("ACTIVE"), person.CanonicalIDIsNil()).OnlyID(e.ctx)
	if ent.IsNotFound(err) {
		return subjectResolution{}, roles.ErrConflict
	}
	if err != nil {
		return subjectResolution{}, err
	}
	return subjectResolution{root: root, existing: true, aliases: aliases}, nil
}

// issueOwner 按保留人及其全部已核准别名查唯一有效绑定，缺失或重复均拒绝。
func (e *entrySession) issueOwner(root, original string, aliases map[string]string) (*data.EntryOwner, error) {
	// 归并链上的旧别名绑定和新根绑定都属于同一人。
	keys := []string{root, original}
	for key := range aliases {
		if perstore.PolicyPerson(key, aliases) == root {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	// 只接受当前生效且唯一的绑定，缺失或重复不能退回新开户。
	rows, err := e.Tx.HcmPersonBinding.Query().Where(binding.PersonKeyIn(keys...), binding.BoundAtLTE(e.Now),
		binding.EndedAtIsNil()).Order(ent.Asc(binding.FieldID)).Limit(2).All(e.ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, roles.ErrConflict
	}
	return e.ownerClock(rows[0])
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

// 直接发起与草稿发起共用同一发单依据，只跳过草稿读取，不另建账号或规则。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/roles"
)

// validDirectInput 直接发起使用补齐后的登记号，页面不能自带核验引用或摘要。
func validDirectInput(q *api.PersonnelIssueRequest) bool {
	if q == nil || q.GetDraft() != nil || !validKey(q.GetRequestId()) || !q.GetConfirmed() || !validKey(q.GetRegistration()) ||
		q.GetLogin() == "" || q.GetName() == "" {
		return false
	}
	return validDirectTerms(q.GetTerms()) && (q.GetMode() == "SELF" || q.GetMode() == "PROXY")
}

// validDirectTerms 直接发起缺少任一安排都不得落单。
func validDirectTerms(t *api.PersonnelIssueTerms) bool {
	if t == nil || t.GetCompany() == "" || t.GetStore() == "" || t.GetPosition() == "" || t.GetStart() == "" ||
		t.GetEmployment() == "" || t.GetPayGroup() == "" || t.GetAmount() == "" {
		return false
	}
	return t.GetSeat() == "" || t.GetSeat() == "COUNT" || t.GetSeat() == "EXEMPT"
}

// PlanDirect 只读复核已核登记、岗位和上级，任何缺项都退回重选。
func (s SelfAccess) PlanDirect(ctx context.Context, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	if s.Store == nil || !validDirectInput(in) {
		return nil, roles.ErrInvalid
	}
	return personnelWork(ctx, s, personnelReadOnly, func(w *workSession) (*EntryIssuePlan, error) {
		e := &entrySession{workSession: w, input: &api.PersonnelDraftRequest{ObjectId: in.GetTerms().GetStore()}}
		return e.planDirect(s, in)
	})
}

// planDirect 直接发起的公司只取本次安排，门店仍由当前授权范围决定。
func (e *entrySession) planDirect(s SelfAccess, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	if err := e.entryAccess(s); err != nil {
		return nil, fmt.Errorf("entryAccess: %w", err)
	}
	e.company = in.GetTerms().GetCompany()
	b, err := e.directBuild(in)
	if err != nil {
		return nil, err
	}
	return e.directPlan(in, b)
}

// directBuild 生成同一事务内可回读的登记、安排和发单依据。
func (e *entrySession) directBuild(in *api.PersonnelIssueRequest) (*directBuild, error) {
	if err := e.issuePageFields(in); err != nil {
		return nil, err
	}
	g, err := e.directRegistration(in)
	if err != nil {
		return nil, fmt.Errorf("registration: %w", err)
	}
	// 账号核对后再按实际岗位与日期检查安排。
	d := entryRecord{body: entryPayload{Data: issueDraftData(in.GetTerms())}}
	t, err := e.issueTerms(in, d, g.Subject)
	if err != nil {
		return nil, fmt.Errorf("terms: %w", err)
	}
	v, err := e.issueFromDirect(in, g, t)
	if err != nil {
		return nil, fmt.Errorf("direct: %w", err)
	}
	return &directBuild{Issue: v, Terms: t}, nil
}

// directPlan 代录原因与草稿路径共用同一规则。
func (e *entrySession) directPlan(in *api.PersonnelIssueRequest, b *directBuild) (*EntryIssuePlan, error) {
	proxy, ok := IssueProxy{Kind: in.GetProxyKind(), Detail: in.GetProxyDetail()}.normal(in.GetMode())
	if !ok {
		return nil, roles.ErrInvalid
	}
	v := b.Issue
	return &EntryIssuePlan{Rehire: e.access.rehireAccess, Issue: v, Offer: b.Terms.Offer, Catalog: b.Terms.Catalog, Proxy: proxy, Tenant: int64(v.Registration.Tenant),
		Login: v.Registration.Login, Digest: issueDigest(in)}, nil
}

// directBuild 直接发起复核后的同一依据。
type directBuild struct {
	Issue data.EntryIssue // 登记、账号、范围及版本
	Terms issuePlanTerms  // 已核安排和报价
}

// matchEntryStore 直接发起按门店键授权，草稿仍按来源对象授权。
func (e *entrySession) matchEntryStore(r personnelRead) (string, bool) {
	if e.input.SourceKey == "" {
		return e.input.ObjectId, r.matchStoreKey(e.input.ObjectId, "entry")
	}
	return r.matchStore(e.input.ObjectId, "entry")
}

// issueDraftData 把本次安排投影成与草稿相同的只读字段，不构造来源或修订。
func issueDraftData(t *api.PersonnelIssueTerms) *api.PersonnelDraftData {
	return &api.PersonnelDraftData{EmployerKey: textPtr(t.GetCompany()), PositionKey: textPtr(t.GetPosition()), ArrivalDate: textPtr(t.GetStart()),
		PayGroup: textPtr(t.GetPayGroup()), Relation: textPtr(t.GetEmployment())}
}

// textPtr 只复制非空文本，空值保持缺省。
func textPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// issueFromDirect 新原单由本次事务建立，登记必须已核且未占用原单。
func (e *entrySession) issueFromDirect(in *api.PersonnelIssueRequest, g data.EntryRegistration, t issuePlanTerms) (data.EntryIssue, error) {
	store, err := parseStore(e.store)
	if err != nil {
		return data.EntryIssue{}, err
	}
	g.Tenant, g.Book, g.Issuer, g.At = e.Actor.TenantID, e.Actor.BookID, e.owner.MemberID, e.Now
	// 已核原工作时沿用同一核对取得的账号，不再用普通登记猜测归属。
	g.AfterVerified = data.AssociateEntry(g.Tenant)
	if in.RehireEmploymentNo == "" {
		err = e.attachOwner(&g)
	}
	if err != nil {
		return data.EntryIssue{}, err
	}
	w, err := e.issueWritable(store)
	if err != nil {
		return data.EntryIssue{}, err
	}
	return data.EntryIssue{Registration: g, Binding: e.owner.BindingID, Store: store, Start: t.Offer.Start, Mode: in.GetMode(), Writable: w}, nil
}

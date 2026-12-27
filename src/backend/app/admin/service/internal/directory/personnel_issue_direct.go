// 直接发起与草稿发起共用同一发单依据，只跳过草稿读取，不另建账号或规则。
package directory

import (
	"context"
	"fmt"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// validDirectInput 直接发起必须已有已核登记，页面不能自带核验引用或摘要。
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

// LockDirect 在调用方事务内复用同一直接发单规划，供 IssuePort 冻结范围。
func (s SelfAccess) LockDirect(ctx context.Context, tx *ent.Tx, in *api.PersonnelIssueRequest, now time.Time) (*EntryIssuePlan, error) {
	if tx == nil || !validDirectInput(in) {
		return nil, roles.ErrInvalid
	}
	actor := s.personnelActor()
	w := &workSession{ctx: viewer.NewSystemViewerContext(ctx), subject: s.User,
		Editor: roles.Editor{Tx: tx, Actor: actor, AccountSnapshot: roles.AccountSnapshot{Now: now}}}
	e := &entrySession{workSession: w, input: &api.PersonnelDraftRequest{ObjectId: in.GetTerms().GetStore()}}
	return e.planDirect(s, in)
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
	g, err := e.issueRegistrationEntry(in, 0)
	if err != nil {
		return nil, fmt.Errorf("registration: %w", err)
	}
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
	return &EntryIssuePlan{Issue: v, Offer: b.Terms.Offer, Catalog: b.Terms.Catalog, Proxy: proxy, Tenant: int64(v.Registration.Tenant),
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
	g.AfterVerified = data.AssociateEntry(g.Tenant)
	if err = e.attachOwner(&g); err != nil {
		return data.EntryIssue{}, err
	}
	w, err := e.issueWritable(store)
	if err != nil {
		return data.EntryIssue{}, err
	}
	return data.EntryIssue{Registration: g, Binding: e.owner.BindingID, Store: store, Start: t.Offer.Start, Mode: in.GetMode(), Writable: w}, nil
}

// IssueDirect 登记、账号、原单和在办只在一个命令事务内完成。
func (s SelfAccess) IssueDirect(ctx context.Context, in *api.PersonnelIssueRequest, seal IssueSeal) (*api.PersonnelIssueReply, error) {
	if seal == nil {
		return nil, roles.ErrInvalid
	}
	plan, err := s.PlanDirect(ctx, in)
	if err != nil || plan == nil {
		return nil, err
	}
	return personnelWork(ctx, s, personnelCommand, func(w *workSession) (*api.PersonnelIssueReply, error) {
		return w.writeDirect(in, plan, seal)
	})
}

// writeDirect 先记录命令再开户，任何失败由同一事务回滚。
func (w *workSession) writeDirect(in *api.PersonnelIssueRequest, plan *EntryIssuePlan, seal IssueSeal) (*api.PersonnelIssueReply, error) {
	req := w.directRequest(in, plan)
	cmd, err := w.prior(req)
	if err != nil {
		return nil, err
	}
	if cmd != nil {
		return w.directReply(cmd, plan)
	}
	return w.commitDirect(req, plan, seal)
}

// directRequest 命令键只含服务端登记和本次可见请求号。
func (w *workSession) directRequest(in *api.PersonnelIssueRequest, plan *EntryIssuePlan) flow.Request {
	return flow.Request{TenantID: plan.Issue.Registration.Tenant, BookID: plan.Issue.Registration.Book,
		ActorKey: w.personnelActor(plan.Issue.Binding), ActionCode: "PER_ENTRY_ISSUE", ObjectKey: "entry:" + plan.Issue.Registration.Key,
		RequestKey: in.GetRequestId(), Digest: plan.Digest}
}

// commitDirect 首次发单在同一事务写入命令、账号、登记、原单和在办。
func (w *workSession) commitDirect(req flow.Request, plan *EntryIssuePlan, seal IssueSeal) (*api.PersonnelIssueReply, error) {
	cmd, err := w.record(req, "pending", "ACCEPTED")
	if err != nil {
		return nil, err
	}
	plan.Issue.Registration.Command = cmd.ID
	id, err := data.IssueEntry(w.ctx, w.Tx, plan.Issue, plan.seal(seal))
	if err != nil {
		return nil, err
	}
	return w.finishDirect(cmd, id, plan)
}

// finishDirect 命令结果只保存原单号，重放按该号回读办理稿。
func (w *workSession) finishDirect(cmd *ent.HcmCommand, id int64, plan *EntryIssuePlan) (*api.PersonnelIssueReply, error) {
	if err := w.Tx.HcmCommand.UpdateOneID(cmd.ID).SetResultRef(fmt.Sprint(id)).Exec(w.ctx); err != nil {
		return nil, err
	}
	cmd.ResultRef = fmt.Sprint(id)
	if _, err := w.log(cmd, "case:"+fmt.Sprint(id), workLog{Receipt: id}); err != nil {
		return nil, err
	}
	return w.directReply(cmd, plan)
}

// directReply 只回读本次原单的办理稿，重放不重新开户。
func (w *workSession) directReply(cmd *ent.HcmCommand, plan *EntryIssuePlan) (*api.PersonnelIssueReply, error) {
	// 未完成首笔写入的命令没有可回读原单。
	id, err := strconv.ParseInt(cmd.ResultRef, 10, 64)
	if err != nil || id <= 0 {
		return nil, roles.ErrConflict
	}
	// 办理稿是本次事务唯一可回执状态。
	row, err := w.Tx.HcmPerDocket.Query().Where(docket.TenantID(int64(plan.Issue.Registration.Tenant)),
		docket.BookID(plan.Issue.Registration.Book), docket.CaseID(id)).Only(w.ctx)
	if err != nil {
		return nil, err
	}
	return &api.PersonnelIssueReply{CaseId: fmt.Sprint(id), RevisionId: fmt.Sprint(row.RevisionID), DocketId: fmt.Sprint(row.ID),
		State: row.Stage, Registration: plan.Issue.Registration.Key, Login: plan.Login}, nil
}

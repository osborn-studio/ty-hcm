// 发单沿用草稿授权、公共命令及审计。调用方只交付已核登记和密封操作，不向浏览器暴露账号选择。
package directory

import (
	"context"
	"fmt"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// EntryRegistrationCommand 仅供发单服务调用，正文摘要由资料服务在受控边界按规范内容生成。
type EntryRegistrationCommand struct {
	Source    *api.PersonnelDraftRequest // 原核准来源及本次请求号
	Direct    *api.PersonnelIssueRequest // 直接发起输入，锁内重新核权与安排
	Plan      *EntryIssuePlan            // 正式入口的完整已核计划
	Issue     data.EntryIssue            // 已查重的登记及开户依据
	Seal      data.SealEntry             // 调用方已封装的同事务密封
	IssueSeal IssueSeal                  // 正式入口在锁内按本次安排密封的实现
}

// valid 只接受完整草稿或完整直接发起，不能混用两种依据。
func (q EntryRegistrationCommand) valid() bool {
	if q.Issue.Registration.Key == "" || q.Seal == nil && (q.IssueSeal == nil || q.Plan == nil) {
		return false
	}
	if q.Source != nil {
		return q.Direct == nil && validKey(q.Source.RequestId) && q.Issue.Registration.Case > 0
	}
	return q.Direct != nil && q.IssueSeal != nil && q.Plan != nil && validDirectInput(q.Direct)
}

// sealFor 以锁内本次登记构建密封闭包，既有单元测试可继续使用已封装 Seal。
func (q EntryRegistrationCommand) sealFor(issue data.EntryIssue, plan *EntryIssuePlan) data.SealEntry {
	if q.IssueSeal == nil {
		return q.Seal
	}
	p := EntryIssuePlan{Issue: issue}
	if plan != nil {
		p = *plan
		p.Issue = issue
	}
	return p.seal(q.IssueSeal)
}

// RegisterEntry 首次发单唯一写入口，复用 Command.Run 的账号、登录名、企业锁及未知回执处理。
func (s SelfAccess) RegisterEntry(ctx context.Context, q EntryRegistrationCommand) (int64, error) {
	if s.Store == nil || !q.valid() {
		return 0, roles.ErrInvalid
	}
	a := s.personnelActor()
	scope := &data.PERApprovalScope{Tenant: int64(a.TenantID), Book: a.BookID, Case: q.Issue.Registration.Case}
	op := roles.AccountOperation{Write: true, Username: q.Issue.Registration.Login, Related: approvalSubjects(scope)}
	// 沿用已有账号时必须在企业锁之前取得其代次锁。
	if owner := q.Issue.Registration.Owner; owner != nil {
		op.TargetID = owner.User
	}
	w := commandWork{cmd: &perstore.Command{}, op: op}
	w.op.Run = q.registrationWork(s, scope, w.cmd)
	if err := w.execute(ctx, s, a); err != nil {
		return 0, err
	}
	return scope.Case, nil
}

// registrationWork 每次重试按本次真实绑定核对原稿，未知提交只核权查回执。
func (q EntryRegistrationCommand) registrationWork(s SelfAccess, scope *data.PERApprovalScope, cmd *perstore.Command) func(context.Context, *ent.Tx, roles.AccountSnapshot) error {
	return func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		if !cmd.LookupOnly() {
			if err := checkPersonnelLock(scope.Lock(ctx, tx)); err != nil {
				return err
			}
		}
		x := &workSession{ctx: ctx, subject: s.User, command: cmd, Editor: roles.Editor{Tx: tx, Actor: s.personnelActor(), AccountSnapshot: v}}
		// 直接发起在锁内重新核权并生成安排。
		if q.Direct != nil {
			return q.acceptDirect(s, x, scope)
		}
		e := &entrySession{workSession: x, input: q.Source}
		if err := e.authorize(s); err != nil {
			return err
		}
		return e.acceptRegistration(q)
	}
}

// acceptDirect 锁内重算同一直接发单计划，重复请求只回查原命令。
func (q EntryRegistrationCommand) acceptDirect(s SelfAccess, x *workSession, scope *data.PERApprovalScope) error {
	// 直接发起在锁内重算同一份登记、安排和报价。
	e := &entrySession{workSession: x, input: &api.PersonnelDraftRequest{ObjectId: q.Direct.GetTerms().GetStore()}}
	plan, err := e.planDirect(s, q.Direct)
	if err != nil {
		return err
	}
	// 先按本次请求号回查原命令，重复提交只回原单。
	req := e.directRequest(q.Direct, plan)
	saved, err := e.prior(req)
	if err != nil {
		return err
	}
	if saved != nil {
		id, err := strconv.ParseInt(saved.ResultRef, 10, 64)
		if err != nil || id <= 0 {
			return roles.ErrConflict
		}
		scope.Case = id
		return nil
	}
	return e.issueDirect(q, req, plan, scope)
}

// directRequest 命令键只含服务端登记和本次可见请求号。
func (e *entrySession) directRequest(in *api.PersonnelIssueRequest, plan *EntryIssuePlan) flow.Request {
	return flow.Request{TenantID: plan.Issue.Registration.Tenant, BookID: plan.Issue.Registration.Book,
		ActorKey: e.personnelActor(plan.Issue.Binding), ActionCode: "PER_ENTRY_ISSUE", ObjectKey: "entry:" + plan.Issue.Registration.Key,
		RequestKey: in.GetRequestId(), Digest: plan.Digest}
}

// RegisteredIssue 在调用方已加锁、已核权的首次发单事务内提交命令、开户和事件。
type RegisteredIssue struct {
	Actor   roles.Actor     // 调用方当前已锁会话
	Request flow.Request    // 命令动作、对象键、请求号和摘要
	Issue   data.EntryIssue // 已核登记、填写范围及开户依据
	Seal    data.SealEntry  // 同事务密封
}

// IssueRegistered 复用同一发单命令和开户核心，供批量导入等非 HTTP 入口在同一事务接入。
func IssueRegistered(ctx context.Context, tx *ent.Tx, q RegisteredIssue) (int64, int64, error) {
	if !registeredValid(tx, q) {
		return 0, 0, roles.ErrInvalid
	}
	e := registeredSession(ctx, tx, q)
	saved, err := e.prior(q.Request)
	if err != nil {
		return 0, 0, err
	}
	if saved != nil {
		return registeredReplay(saved)
	}
	return registeredCommit(e, tx, q)
}

// registeredValid 只接受已核动作、请求号、登记键和密封操作。
func registeredValid(tx *ent.Tx, q RegisteredIssue) bool {
	return tx != nil && q.Seal != nil && q.Issue.Registration.Key != "" && q.Request.ActionCode == "PER_ENTRY_ISSUE" && validKey(q.Request.RequestKey)
}

// registeredSession 沿用调用方已锁事务，事件账套以原请求为准。
func registeredSession(ctx context.Context, tx *ent.Tx, q RegisteredIssue) *entrySession {
	actor := q.Actor
	actor.BookID = q.Request.BookID
	return &entrySession{workSession: &workSession{ctx: viewer.NewSystemViewerContext(ctx), Editor: roles.Editor{Tx: tx, Actor: actor}}}
}

// registeredReplay 已提交命令只返回原单号和命令号。
func registeredReplay(saved *ent.HcmCommand) (int64, int64, error) {
	id, err := strconv.ParseInt(saved.ResultRef, 10, 64)
	if err != nil || id <= 0 {
		return 0, 0, roles.ErrConflict
	}
	return id, saved.ID, nil
}

// registeredCommit 同一事务写命令、开户、结果回写和审计事件。
func registeredCommit(e *entrySession, tx *ent.Tx, q RegisteredIssue) (int64, int64, error) {
	// 命令必须先取得编号供登记和通知引用。
	cmd, err := e.record(q.Request, "pending", "ACCEPTED")
	if err != nil {
		return 0, 0, err
	}
	v := q.Issue
	v.Registration.Command = cmd.ID
	// 开户、登记、在原单和密封统一由仓储执行。
	id, err := data.IssueEntry(e.ctx, tx, v, q.Seal)
	if err != nil {
		return 0, 0, err
	}
	// 结果回写和审计与开户同事务，失败整笔回滚。
	if err = tx.HcmCommand.UpdateOneID(cmd.ID).SetResultRef(fmt.Sprint(id)).Exec(e.ctx); err != nil {
		return 0, 0, err
	}
	cmd.ResultRef = fmt.Sprint(id)
	if _, err = e.log(cmd, "case:"+fmt.Sprint(id), workLog{Receipt: id}); err != nil {
		return 0, 0, err
	}
	return id, cmd.ID, nil
}

// issueDirect 首次发单在同一事务写入命令、账号、登记、原单和在办。
func (e *entrySession) issueDirect(q EntryRegistrationCommand, req flow.Request, plan *EntryIssuePlan, scope *data.PERApprovalScope) error {
	id, _, err := IssueRegistered(e.ctx, e.Tx, RegisteredIssue{Actor: e.Actor, Request: req, Issue: plan.Issue, Seal: q.sealFor(plan.Issue, plan)})
	if err != nil {
		return err
	}
	scope.Case = id
	return nil
}

// acceptRegistration 先查核准门店和原经办，重放也不可借用他人的请求。
func (e *entrySession) acceptRegistration(q EntryRegistrationCommand) error {
	v := q.Issue
	r, err := e.readOwned(v.Revision)
	if err != nil {
		return err
	}
	a := &v.Registration
	if r.row.CaseID != a.Case || e.store != fmt.Sprint(v.Store) || e.company != a.Company {
		return roles.ErrConflict
	}
	a.Tenant, a.Book, a.Issuer, a.At = e.Actor.TenantID, e.Actor.BookID, e.owner.MemberID, e.Now
	v.Binding = e.owner.BindingID
	return e.issueOrReplay(v, q.sealFor(v, q.Plan))
}

// issueOrReplay 回执只能对应同一修订，重传不会再次密封和开户。
func (e *entrySession) issueOrReplay(v data.EntryIssue, seal data.SealEntry) error {
	req := e.registrationRequest(v)
	saved, err := e.prior(req)
	if err != nil {
		return err
	}
	if saved != nil {
		if saved.ResultRef != fmt.Sprint(v.Revision) {
			return roles.ErrConflict
		}
		return nil
	}
	return e.issueRegistration(req, v, seal)
}

// registrationRequest 不把登录名和姓名写进命令，绑定经办、原稿、账号选择摘要及填写方式。
func (e *entrySession) registrationRequest(v data.EntryIssue) flow.Request {
	a := v.Registration
	digest := orgDigest(a.Key, a.ScopeDigest, a.BodyDigest, v.Store, v.Revision, v.Expected, v.DocketVersion, v.Mode, v.Start, v.Writable, e.digest)
	return flow.Request{TenantID: a.Tenant, BookID: a.Book, ActorKey: e.personnelActor(v.Binding), ActionCode: "PER_ENTRY_ISSUE",
		ObjectKey: fmt.Sprintf("case:%d", a.Case), RequestKey: e.input.RequestId, Digest: digest}
}

// issueRegistration 受理号先供开户和通知引用，失败由外层整笔回滚。
func (e *entrySession) issueRegistration(req flow.Request, v data.EntryIssue, seal data.SealEntry) error {
	c, err := e.record(req, fmt.Sprint(v.Revision), "COMPLETED")
	if err != nil {
		return err
	}
	v.Registration.Command = c.ID
	// 已核准本人须在原命令事务关联到办理登记。
	v.Registration.AfterVerified = data.AssociateEntry(v.Registration.Tenant)
	id, err := data.IssueEntry(e.ctx, e.Tx, v, seal)
	if err != nil {
		return err
	}
	row, err := e.Tx.HcmPerDocket.Query().Where(d.TenantID(c.TenantID), d.BookID(req.BookID), d.CaseID(id), d.RevisionID(v.Revision)).Only(e.ctx)
	if err != nil {
		return err
	}
	return e.registrationEvent(c, row)
}

// registrationEvent 同一登记另键重传只留回查事件，不再登记一次变更。
func (e *entrySession) registrationEvent(c *ent.HcmCommand, row *ent.HcmPerDocket) error {
	event, err := e.log(c, c.ObjectKey, workLog{After: row.Version, Receipt: row.ID})
	if err != nil {
		return err
	}
	current, err := e.Tx.HcmPerInvolvement.Query().Where(i.CommandID(c.ID), i.RevisionID(row.RevisionID), i.RoleCode("HANDLER")).Exist(e.ctx)
	if err != nil || !current {
		return err
	}
	return e.Tx.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).SetCommandID(c.ID).
		SetEventID(event).SetObjectKind("DOCKET").SetObjectID(row.ID).SetObjectVersion(row.Version).SetAfterRef(fmt.Sprintf("docket:%d:%d", row.ID, row.Version)).Exec(e.ctx)
}

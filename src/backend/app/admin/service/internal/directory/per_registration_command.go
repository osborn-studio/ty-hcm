// 发单沿用草稿授权、公共命令及审计。调用方只交付已核登记和密封操作，不向浏览器暴露账号选择。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryRegistrationCommand 仅供发单服务调用，正文摘要由资料服务在受控边界按规范内容生成。
type EntryRegistrationCommand struct {
	Source *api.PersonnelDraftRequest // 原核准来源及本次请求号
	Issue  data.EntryIssue            // 已查重的登记及开户依据
	Seal   data.SealEntry             // 同事务密封
}

// RegisterEntry 复用 Command.Run 的账号、登录名、企业锁及未知回执处理。
func (s SelfAccess) RegisterEntry(ctx context.Context, q EntryRegistrationCommand) (int64, error) {
	if s.Store == nil || q.Source == nil || !validKey(q.Source.RequestId) || q.Issue.Registration.Case <= 0 || q.Seal == nil {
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
		e := &entrySession{workSession: x, input: q.Source}
		if err := e.authorize(s); err != nil {
			return err
		}
		return e.acceptRegistration(q)
	}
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
	return e.issueOrReplay(v, q.Seal)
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

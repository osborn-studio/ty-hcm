// 手工发单只承接已保存草稿，登记、账号、原单和在办在同一命令事务内完成。
package directory

import (
	"context"
	"fmt"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IssueProxy 代录原因只在本笔事务内校验，不进入命令摘要或日志。
type IssueProxy struct {
	Kind   string // 不便使用电脑、暂时无法登录、其他
	Detail string // 其他原因的原文
}

// EntryIssuePlan 是锁前可回读、锁内必须重新核对的发单依据。
type EntryIssuePlan struct {
	Source  *api.PersonnelDraftRequest // 原稿引用及本次请求号
	Issue   data.EntryIssue            // 登记、账号及当前原稿
	Offer   per.EntryOffer             // 已核用工安排
	Catalog per.EntryCatalog           // 同一已核安排的可选范围
	Proxy   IssueProxy                 // 已规范化的代录原因
	Tenant  int64                      // 密封所属企业
	Login   string                     // 回执中的登录名
	Digest  string                     // 本次请求的唯一摘要
}

// IssueSeal 由资料服务在命令事务内实现，目录层不持有密钥。
type IssueSeal func(context.Context, *ent.Tx, int64, EntryIssuePlan) (data.EntryRefs, error)

// validIssueInput 只接收草稿目标、发单安排和一次确认，任何来源或身份字段均不采信。
func validIssueInput(q *api.PersonnelIssueRequest) bool {
	if q == nil || !validIssueDraft(q.GetDraft()) || !validKey(q.GetRequestId()) ||
		!q.GetConfirmed() || !validKey(q.GetRegistration()) || q.GetLogin() == "" || q.GetName() == "" || q.GetTerms() == nil {
		return false
	}
	return q.GetMode() == "SELF" || q.GetMode() == "PROXY"
}

// validIssueDraft 发单只读取已保存草稿的目标和来源，不接收编辑内容或保存请求号。
func validIssueDraft(q *api.PersonnelDraftRequest) bool {
	if q == nil || q.GetSourceKey() == "" || q.GetSourceVersion() == "" || q.GetObjectId() == "" ||
		q.GetRevisionId() == "" || q.GetRevisionNo() == "" || q.GetExpectedVersion() == "" {
		return false
	}
	return q.GetOrigin() == "" && q.GetRequestId() == "" && q.GetData() == nil && q.GetUpdateMask() == "" && !q.GetConfirm() && !q.GetClearNote()
}

// normal 本人填写不得夹带代录信息，选择其他时必须写明原因。
func (p IssueProxy) normal(mode string) (IssueProxy, bool) {
	// 本人模式不能夹带任何代录说明。
	if mode == "SELF" {
		return p, p == IssueProxy{}
	}
	if mode != "PROXY" {
		return IssueProxy{}, false
	}
	// 代录只接受预设原因，其他类别必须补说明。
	switch p.Kind {
	case "NO_COMPUTER", "NO_LOGIN":
		return p, p.Detail == ""
	case "OTHER":
		// 其他原因按操作原因上限规范化。
		detail, ok := per.ProfileText(p.Detail, 500)
		p.Detail = detail
		return p, ok
	default:
		return IssueProxy{}, false
	}
}

// PlanIssue 在只读事务内复核原稿、登记和用工安排，写事务仍由 RegisterEntry 重做。
func (s SelfAccess) PlanIssue(ctx context.Context, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	if s.Store == nil || !validIssueInput(in) {
		return nil, roles.ErrInvalid
	}
	return personnelWork(ctx, s, personnelReadOnly, func(w *workSession) (*EntryIssuePlan, error) {
		draft := &entrySession{workSession: w, input: in.GetDraft()}
		return draft.planIssue(s, in)
	})
}

// IssueEntry 复用同一发单写入口，草稿与直接发起只差锁前计划来源。
func (s SelfAccess) IssueEntry(ctx context.Context, in *api.PersonnelIssueRequest, seal IssueSeal) (*api.PersonnelIssueReply, error) {
	// 没有真实密封实现时不得开立任何账号。
	if seal == nil || in == nil {
		return nil, roles.ErrInvalid
	}
	plan, err := s.planEntry(ctx, in)
	if err != nil || plan == nil {
		return nil, err
	}
	// 写事务统一经 RegisterEntry 重新核权、核版本并回查原命令。
	command := EntryRegistrationCommand{Plan: plan, Issue: plan.Issue, IssueSeal: seal}
	if in.GetDraft() == nil {
		command.Direct = in
	} else {
		command.Source = plan.Source
	}
	id, err := s.RegisterEntry(ctx, command)
	if err != nil {
		return nil, err
	}
	return s.issueReply(ctx, id, plan)
}

// planEntry 只按请求是否带已保存稿选择同一套复核。
func (s SelfAccess) planEntry(ctx context.Context, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	if in.GetDraft() == nil {
		return s.PlanDirect(ctx, in)
	}
	if !validIssueInput(in) {
		return nil, roles.ErrInvalid
	}
	plan, err := s.PlanIssue(ctx, in)
	if err != nil || plan == nil {
		return nil, err
	}
	// 命令请求号必须是本次点击号，不能沿用草稿保存号。
	return plan.withRequest(in.GetRequestId())
}

// withRequest 发单命令必须使用本次点击的请求号，不能沿用草稿保存号。
func (p *EntryIssuePlan) withRequest(request string) (*EntryIssuePlan, error) {
	if p == nil || p.Source == nil || !validKey(request) {
		return nil, roles.ErrInvalid
	}
	// 草稿目标只在本笔命令内补请求号，不复制含锁的协议消息。
	p.Source.RequestId = request
	return p, nil
}

// seal 将已核安排交给资料服务，原单标识在开户后由仓储回填。
func (p *EntryIssuePlan) seal(s IssueSeal) data.SealEntry {
	return func(ctx context.Context, tx *ent.Tx, id int64) (data.EntryRefs, error) {
		return s(ctx, tx, id, *p)
	}
}

// issueReply 只回读本次原单的当前办理稿，不把内部字段返回给页面。
func (s SelfAccess) issueReply(ctx context.Context, id int64, p *EntryIssuePlan) (*api.PersonnelIssueReply, error) {
	out, err := personnelWork(ctx, s, personnelReadOnly, func(w *workSession) (*api.PersonnelIssueReply, error) {
		// 回读本次原单当前办理稿；直接发起没有传入稿修订号。
		q := w.Tx.HcmPerDocket.Query().Where(docket.TenantID(int64(p.Issue.Registration.Tenant)),
			docket.BookID(p.Issue.Registration.Book), docket.CaseID(id))
		if p.Issue.Revision > 0 {
			q.Where(docket.RevisionID(p.Issue.Revision))
		}
		row, err := q.Only(w.ctx)
		// 没有办理稿说明事务未留下可回执结果。
		if err != nil {
			return nil, err
		}
		return &api.PersonnelIssueReply{CaseId: fmt.Sprint(id), RevisionId: fmt.Sprint(row.RevisionID), DocketId: fmt.Sprint(row.ID),
			State: row.Stage, Registration: p.Issue.Registration.Key, Login: p.Login}, nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, roles.ErrConflict
	}
	return out, nil
}

// issueDigest 直接发起的请求摘要只覆盖本次选择，不把登录密码或内部标识带入。
func issueDigest(in *api.PersonnelIssueRequest) string {
	q := in.GetTerms()
	return orgDigest("PER_ENTRY_ISSUE", in.GetRegistration(), in.GetLogin(), in.GetName(), in.GetMode(), in.GetProxyKind(), in.GetProxyDetail(),
		q.GetCompany(), q.GetStore(), q.GetPosition(), q.GetStart(), q.GetEmployment(), q.GetProbationEnd(), q.GetNoProbation(), q.GetSupervisor(),
		q.GetSeat(), q.GetExemptReason(), q.GetPayGroup(), q.GetAmount())
}

// parseStore 只接受与授权门店完全一致的十进制文本。
func parseStore(store string) (uint32, error) {
	n, err := strconv.ParseUint(store, 10, 32)
	if err != nil || n == 0 || fmt.Sprint(n) != store {
		return 0, roles.ErrInvalid
	}
	return uint32(n), nil
}

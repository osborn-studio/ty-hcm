// 手工发单支持直接发起和已保存草稿，登记、账号、原单和在办在同一命令事务内完成。
package directory

import (
	"context"
	"fmt"
	"google.golang.org/protobuf/proto"
	"math/big"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IssueProxy 代录原因只在本笔事务内校验，原文不进入命令或日志。
type IssueProxy struct {
	Kind   string // 不便使用电脑、暂时无法登录、其他
	Detail string // 其他原因的原文
}

// EntryIssuePlan 是锁前可回读、锁内必须重新核对的发单依据。
type EntryIssuePlan struct {
	Rehire  data.RehireAccess          // 锁内的原工作与新单办理权限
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
	// 页面草稿不依赖旧模板来源。
	if q.GetOrigin() == "PAGE" {
		return validPageTarget(q)
	}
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

// PlanIssue 只供只读预览复查原稿、登记和用工安排，写事务由 RegisterEntry 在锁内重算。
func (s SelfAccess) PlanIssue(ctx context.Context, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	if s.Store == nil || !validIssueInput(in) {
		return nil, roles.ErrInvalid
	}
	return personnelWork(ctx, s, personnelReadOnly, func(w *workSession) (*EntryIssuePlan, error) {
		draft := &entrySession{workSession: w, input: in.GetDraft()}
		return draft.planIssue(s, in, "")
	})
}

// IssueEntry 复用同一发单写入口，正式请求不携带锁外计划，计划全部在锁内重算。
func (s SelfAccess) IssueEntry(ctx context.Context, in *api.PersonnelIssueRequest, seal IssueSeal, sign func(int64, []byte) (string, error)) (*api.PersonnelIssueReply, error) {
	// 没有真实密封实现时不得开立任何账号。
	if sign == nil || seal == nil || in == nil {
		return nil, roles.ErrInvalid
	}
	// 单独发起按当前经办的请求号稳定分配登记号，原消息不变。
	assigned := in.GetRegistration() == "" && in.GetDraft() == nil
	in = s.numberEntry(in)
	if !validDirectInput(in) && !validIssueInput(in) {
		return nil, roles.ErrInvalid
	}
	// 资料服务只签本次规范选择，不允许缺钥时退回普通摘要。
	intent, err := sign(int64(s.User.TenantID), []byte(issueDigest(in)))
	if err != nil {
		return nil, err
	}
	if intent == "" {
		return nil, roles.ErrInvalid
	}
	// 写事务统一经 RegisterEntry 在锁内重算计划、核对锁键并回查原命令。
	id, plan, err := s.registerEntryPlan(ctx, EntryRegistrationCommand{Request: in, IssueSeal: seal, intent: intent, assigned: assigned})
	if err != nil {
		return nil, err
	}
	return s.issueReply(ctx, id, plan)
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
		// 同一原单只有一份当前办理稿，重放按原登记和原单回读而不依赖旧修订号。
		row, err := w.Tx.HcmPerDocket.Query().Where(docket.TenantID(int64(p.Issue.Registration.Tenant)),
			docket.BookID(p.Issue.Registration.Book), docket.CaseID(id)).Only(w.ctx)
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

// issueDigest 先规范本次输入，再交企业密钥签名。草稿覆盖的显式选择也属于请求意图。
func issueDigest(in *api.PersonnelIssueRequest) string {
	digest := baseIssueDigest(in)
	if in.RehireEmploymentNo != "" {
		return orgDigest(digest, in.RehireEmploymentNo)
	}
	return digest
}

// baseIssueDigest 不带原工作时保留旧发单回查摘要。
func baseIssueDigest(in *api.PersonnelIssueRequest) string {
	q, d := in.GetTerms(), in.GetDraft()
	employment, err := issueRelation(q.GetEmployment())
	if err != nil {
		employment = q.GetEmployment()
	}
	// 无效组合仍须按原文区分，不能通过规范化与已受理请求合并。
	proxy := IssueProxy{Kind: in.GetProxyKind(), Detail: in.GetProxyDetail()}
	if normalized, ok := proxy.normal(in.GetMode()); ok {
		proxy = normalized
	}
	// 草稿保存请求号不参与发单，业务目标和原始版本必须一致。
	return orgDigest("PER_ENTRY_ISSUE", d.GetSourceKey(), d.GetSourceVersion(), d.GetObjectId(), d.GetRevisionId(), d.GetRevisionNo(), d.GetExpectedVersion(),
		in.GetRegistration(), in.GetLogin(), in.GetName(), in.GetMode(), proxy, in.GetConfirmed(),
		q.GetCompany(), q.GetStore(), q.GetPosition(), q.GetStart(), employment, q.GetProbationEnd(), q.GetNoProbation(), q.GetSupervisor(),
		firstText(q.GetSeat(), "COUNT"), q.GetExemptReason(), q.GetPayGroup(), q.GetAmount())
}

// parseStore 只接受与授权门店完全一致的十进制文本。
func parseStore(store string) (uint32, error) {
	n, err := strconv.ParseUint(store, 10, 32)
	if err != nil || n == 0 || fmt.Sprint(n) != store {
		return 0, roles.ErrInvalid
	}
	return uint32(n), nil
}

// numberEntry 同一企业、账套、成员和请求只分配一个十进制登记号。
func (s SelfAccess) numberEntry(in *api.PersonnelIssueRequest) *api.PersonnelIssueRequest {
	// 草稿发起和已有登记保持原输入。
	if in.GetDraft() != nil || in.GetRegistration() != "" {
		return in
	}
	// 登记号独立于载荷，异义仍由命令摘要拦截。
	out := proto.Clone(in).(*api.PersonnelIssueRequest)
	out.Registration = s.entryNumber(in.RequestId)
	return out
}

// entryNumber 取请求范围摘要的前一百二十八位，数据库唯一约束兜底。
func (s SelfAccess) entryNumber(key string) string {
	digest := orgDigest("PER_MANUAL_REGISTRATION", s.User.TenantID, s.User.BookID, s.User.MembershipID, key)
	number, ok := new(big.Int).SetString(digest, 16)
	// 异常摘要不进入发单。
	if !ok {
		return ""
	}
	return number.Rsh(number, 128).String()
}

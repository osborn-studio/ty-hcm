// 锁内回查只验证主库原受理及结果，不会在查空时补单、重派或投递。
package directory

import (
	"context"
	"fmt"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// legacyReceipt 重用受理重放判定，按账号、原绑定、企业账套、请求号及规范摘要核对。
func (x *workSession) legacyReceipt(req flow.Request, prefix string) (*ent.HcmCommand, error) {
	if strings.HasPrefix(req.ActionCode, "PER_") {
		x.command = &perstore.Command{}
	}
	saved, err := x.prior(req)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, roles.ErrNotFound
	}
	if saved.Outcome != "COMPLETED" || saved.ResultRef == "" || saved.BookID == nil {
		return nil, ErrConflict
	}
	return x.legacyEvent(saved, prefix+saved.ResultRef)
}

// legacyEvent 兼容命令必须有指向同一实际结果的审计，不凭孤立编号发放回执。
func (x *workSession) legacyEvent(saved *ent.HcmCommand, object string) (*ent.HcmCommand, error) {
	ok, err := x.Tx.HcmEvent.Query().Where(e.TenantID(saved.TenantID), e.BookID(*saved.BookID), e.CommandID(saved.ID), e.EventCode(saved.ActionCode),
		e.ObjectKey(object), e.TraceID(saved.TraceID), e.ActorKey(saved.ActorKey), e.Outcome(saved.Outcome)).Exist(x.ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrConflict
	}
	return saved, nil
}

// legacyResult 不返回业务载荷、指派依据或原受理的跟踪号。
func legacyResult(row *ent.HcmCommand) *api.PersonnelLegacyReceipt {
	return &api.PersonnelLegacyReceipt{CommandId: fmt.Sprint(row.ID), RequestId: row.RequestKey, Outcome: row.Outcome}
}

// LegacyDraftReceipt 只对有权的当前本人和绑定回查，不打开材料或读取原件。
func (a SelfAccess) LegacyDraftReceipt(ctx context.Context, q *api.PersonnelDraftRequest, action string) (*api.PersonnelLegacyReceipt, error) {
	return personnelWork(ctx, a, personnelReadOnly, func(x *workSession) (*api.PersonnelLegacyReceipt, error) {
		draft := entrySession{workSession: x, input: q}
		if err := draft.authorize(a); err != nil {
			return nil, err
		}
		if err := draft.patchEntry(&api.PersonnelDraftData{}); err != nil {
			return nil, err
		}
		cmd, err := x.legacyReceipt(draft.entryRequest(action), "revision:")
		if err != nil {
			return nil, err
		}
		return draft.legacyDraftResult(cmd)
	})
}

// legacyDraftResult 旧稿编号、来源及当事人均须与原请求相符。
func (e *entrySession) legacyDraftResult(cmd *ent.HcmCommand) (*api.PersonnelLegacyReceipt, error) {
	if e.input.RevisionId != "" && e.input.RevisionId != cmd.ResultRef {
		return nil, ErrConflict
	}
	current, err := e.currentEntry(cmd.ResultRef)
	if err != nil {
		return nil, err
	}
	r := current.row
	out := legacyResult(cmd)
	out.CaseId, out.RevisionId, out.RevisionNo = fmt.Sprint(r.CaseID), fmt.Sprint(r.ID), fmt.Sprint(r.RevisionNo)
	out.Version, out.State = fmt.Sprint(r.Version), r.ApprovalState
	return out, nil
}

// legacyLookup 所有结果仅在读事务和原授权均复核通过后返回。
func (w Workflow) legacyLookup(ctx context.Context, admin bool, run func(*workSession) (*api.PersonnelLegacyReceipt, error)) (*api.PersonnelLegacyReceipt, error) {
	var out *api.PersonnelLegacyReceipt
	err := w.legacyWork(ctx, admin, func(x *workSession) error {
		var err error
		out, err = run(x)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// LegacyTermReceipt 对应新旧 PER_TERM_CREATE、PER_TRANSFER_TAKE 两组命令，不调用创建或接手。
func (w Workflow) LegacyTermReceipt(ctx context.Context, q *api.PersonnelTermRequest, take *api.PersonnelTransferRequest) (*api.PersonnelLegacyReceipt, error) {
	return w.legacyLookup(ctx, false, func(x *workSession) (*api.PersonnelLegacyReceipt, error) {
		t, err := x.termTicket(q)
		if err != nil {
			return nil, err
		}
		if take.GetDraftCaseId() != "" {
			// 接手过的旧草稿仍须校验原单和本次办理身份。
			if err = x.checkLegacyTake(take); err != nil {
				return nil, err
			}
		}
		saved, err := x.legacyReceipt(x.termReadKey(q, take), "case:")
		if err != nil {
			return nil, err
		}
		return t.legacyTermResult(saved, q, take)
	})
}

// termReadKey 使用原来源或承接原单键。priorRow 同时识别升级前的 WF_ 命令。
func (x *workSession) termReadKey(q *api.PersonnelTermRequest, take *api.PersonnelTransferRequest) flow.Request {
	action, obj, body := "PER_TERM_CREATE", "source:"+orgDigest(q.SourceKey, q.SourceVersion), any(q)
	if take.GetDraftCaseId() != "" {
		action, obj, body = "PER_TRANSFER_TAKE", "case:"+take.DraftCaseId, take
	}
	req := x.request(action, q.RequestId, obj, body)
	req.ActionCode, req.ActorKey = action, x.personnelActor(x.me.BindingID)
	return req
}

// legacyTermResult 再核实际表单、原来源、办理身份及双方当前资格。
func (t *approvalTicket) legacyTermResult(cmd *ent.HcmCommand, q *api.PersonnelTermRequest, take *api.PersonnelTransferRequest) (*api.PersonnelLegacyReceipt, error) {
	if take.GetDraftCaseId() != "" && cmd.ResultRef != take.DraftCaseId {
		return nil, ErrConflict
	}
	result, err := t.termReplay(cmd.ResultRef)
	if err != nil {
		return nil, err
	}
	if result.TermAxis != q.Axis || result.EffectiveOn != q.EffectiveOn {
		return nil, ErrConflict
	}
	out := legacyResult(cmd)
	out.CaseId, out.RevisionId, out.RevisionNo = result.CaseId, result.RevisionId, result.RevisionNo
	out.Version, out.State, out.AcceptNo = result.Version, result.State, result.AcceptNo
	return out, nil
}

// LegacyRuleReceipt 只回读原发布标识及版本。不选择现行窗口，不重建审批池。
func (w Workflow) LegacyRuleReceipt(ctx context.Context, q *api.PersonnelRuleRequest, form string) (*api.PersonnelLegacyReceipt, error) {
	return w.legacyLookup(ctx, true, func(x *workSession) (*api.PersonnelLegacyReceipt, error) {
		r, s := q.GetChange().GetRule(), q.GetSource()
		if form == "" || s == nil || r == nil || r.Business != "PER" || r.ObjectId != s.ObjectId {
			return nil, ErrInvalid
		}
		company, store, err := x.approvalCompany(s)
		if err != nil {
			return nil, err
		}
		// 按表单和原发布参数还原命令域，避免不同规则共用回执。
		req := x.request(publicationCode(form), q.Change.RequestKey, form+":"+orgDigest(company, store)[:40], q)
		saved, err := x.legacyReceipt(req, "")
		if err != nil {
			return nil, err
		}
		return x.legacyRuleResult(saved, form, company)
	})
}

// legacyRuleResult 原规则须仍在当前企业账套内且与原配置表单相符。
func (x *workSession) legacyRuleResult(cmd *ent.HcmCommand, form, company string) (*api.PersonnelLegacyReceipt, error) {
	rules, err := x.approvalRules()
	if err != nil {
		return nil, err
	}
	for _, row := range rules {
		if ruleRef(row.row.ID) == cmd.ResultRef && row.rule.FormKey == form && row.rule.CompanyKey == company && row.row.PublishedBy == int64(x.Actor.UserID) {
			out := legacyResult(cmd)
			out.RuleId, out.Version = fmt.Sprint(row.row.ID), fmt.Sprint(row.row.RevisionNo)
			return out, nil
		}
	}
	return nil, ErrConflict
}

// 审批拒绝只记录安全依据，原单和草稿独立核验。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/orgperiod"

	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// refusal 拒绝操作回滚后，独立核验登录并记录最少信息，不记录传入的对象、姓名、说明或正文。
func (w Workflow) refusal(ctx context.Context) error {
	a := w.Editor.Actor
	err := w.Editor.Access.WithSubject(ctx, a, func(ctx context.Context, tx *ent.Tx, _ time.Time) error {
		if err := identity.RecheckBook(ctx, tx.Client(), w.User); err != nil {
			return ErrForbidden
		}
		return tx.HcmEvent.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetTraceID(workflowTrace(ctx)).
			SetObjectKey("workflow:" + w.Endpoint).SetActorKey(accessPrincipal(a)).SetEventCode("WF_DENIED").
			SetOutcome("DENIED").SetReasonCode("WORKFLOW_FORBIDDEN").SetDetails([]byte("{}")).Exec(ctx)
	})
	if err != nil {
		return err
	}
	return ErrForbidden
}

// validDraft 已填值必须格式正确。改隶时不接受来自浏览器的不同负责人。
func (t *ticket) validDraft(a *api.OrgApproval) bool {
	if !slices.Contains([]string{"", "BRAND", "COMPANY", "DEPARTMENT", "STORE", "STALL"}, a.Kind) {
		return false
	}
	if a.EffectiveOn != "" {
		if _, err := time.Parse(time.DateOnly, a.EffectiveOn); err != nil {
			return false
		}
	}
	if !draftText(a.Name, 100) || !draftText(a.Code, 64) || !draftText(a.Brand, 64) || a.Reason != "" && !orgText(a.Reason) {
		return false
	}
	return t.originalStore(a)
}

// draftText 允许留空，禁止不可见控制字符。
func draftText(v string, limit int) bool {
	return strings.TrimSpace(v) == v && utf8.RuneCountInString(v) <= limit && strings.IndexFunc(v, unicode.IsControl) < 0
}

// exceptional 只有独立的异常退回权才可关闭无合法经办人的受阻申请。
func (t *ticket) exceptional() bool {
	v := t.Value
	if v.State != "BLOCKED" || t.me == nil || t.me.Person == v.Owner.PersonKey || !t.allow(t.me, "exception_return") {
		return false
	}
	owner := t.team.Members[v.Owner.MemberID]
	withdraw := workActor(owner) == v.Submitter && t.canStart(owner) && t.allow(owner, "withdraw")
	_, err := t.selected(v.Step)
	return err != nil && (!withdraw || t.fixedUnavailable())
}

// fixedUnavailable 只有冻结的指定人员消失才视为必须改规则，普通暂时失权不能替代此证明。
func (t *ticket) fixedUnavailable() bool {
	r := t.rule()
	if r == nil || t.Value.Step < 1 || int(t.Value.Step) > len(r.rule.Nodes) {
		return false
	}
	n := r.rule.Nodes[t.Value.Step-1]
	if n.Mode != "PERSON" {
		return false
	}
	for _, m := range t.team.Members {
		if m.Person == n.PersonKey {
			return false
		}
	}
	return true
}

// originalStore 按原门店资料冻结负责人。
func (t *ticket) originalStore(a *api.OrgApproval) bool {

	if a.Action != "MOVE" {
		return true
	}
	nodes, err := orgperiod.At(t.history.rows, t.history.root, t.history.today)
	n := nodes[a.OrgId]
	if err != nil || n.Kind != a.Kind || a.Name != n.Name || a.Code != n.Code || a.LeaderId != 0 && a.LeaderId != n.LeaderID {
		return false
	}
	a.LeaderId = n.LeaderID
	return true

}

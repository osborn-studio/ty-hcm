package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"slices"
	"strings"
	"time"
)

// Preview 预览只展示本次获权的修订和候选，不写入表单或执行组织变更。
func (w Workflow) Preview(ctx context.Context, q *api.WorkAction) (*api.WorkPreview, error) {
	var out *api.WorkPreview
	err := w.run(ctx, false, false, func(x *workSession) error {
		t, err := x.forAction(q)
		if err != nil {
			return err
		}
		if err = t.match(q); err != nil {
			return err
		}
		out, _ = t.preview(q)
		return nil
	})
	return out, err
}

// forAction 首次保存不允许夹带原单版本，后续除草稿外禁止覆盖表单。
func (x *workSession) forAction(q *api.WorkAction) (*ticket, error) {
	if x.me == nil {
		return nil, ErrForbidden
	}
	if q == nil || len(q.Reason) > 2000 || strings.ContainsRune(q.Reason, 0) {
		return nil, ErrInvalid
	}
	if q.CaseId == 0 && q.Action == "SAVE" {
		if q.Revision != 0 || q.Version != 0 || q.Generation != 0 || q.ExecutionVersion != 0 {
			return nil, ErrInvalid
		}
		s := x.choice(q.Form.GetBusiness(), q.Form.GetObjectId())
		if s == nil {
			return nil, ErrForbidden
		}
		t := x.blank(s)
		return t, t.fill(q.Form)
	}
	return x.existing(q)
}

// match 核对整单、当前步骤代次和指令版本。
func (t *ticket) match(q *api.WorkAction) error {
	if t.row == nil {
		return nil
	}
	if q.Version != t.Value.Version || q.Revision != t.Value.Number || q.Generation != t.Value.Generation {
		return ErrConflict
	}
	if t.execution != nil && t.execution.Version != q.ExecutionVersion || t.execution == nil && q.ExecutionVersion != 0 {
		return ErrConflict
	}
	return nil
}

// fill 申请人不能自行填写批准编号或改动其他范围。
func (t *ticket) fill(f *api.WorkForm) error {
	a := f.GetOrganization()
	if a == nil || f.Business != t.Form.Business || f.ObjectId != t.Form.ObjectId || a.ApprovalId != "" || a.Action != f.Business || (a.Action == "MERGE") != (a.MergeId != 0) {
		return ErrInvalid
	}
	if structural(f.Business) && (f.Business != "MOVE" || f.GuardVersion != 0) {
		return t.closeDraft(f)
	}
	if f.Business == "UPDATE" {
		return t.fillPatch(f)
	}
	return t.fillOriginal(f)
}

// fillOriginal 旧版仅受理新增或门店改隶，范围和字段不得夹带。
func (t *ticket) fillOriginal(f *api.WorkForm) error {
	a := f.Organization
	if len(f.Fields) > 0 || f.ClearLeader || f.GuardVersion != 0 {
		return ErrInvalid
	}
	if f.Business == "CREATE" && (a.OrgId != 0 || a.ParentId != t.Scope) {
		return ErrInvalid
	}
	if f.Business == "MOVE" && (a.OrgId != t.Scope || a.Kind != "STORE") {
		return ErrInvalid
	}
	if !t.validDraft(a) {
		return ErrInvalid
	}
	return t.acceptForm(f)
}

// preview 摘要包含当前人员、企业、会话、选账代次、组织版本及本次动作。
func (t *ticket) preview(q *api.WorkAction) (*api.WorkPreview, flow.Basis) {
	p := &api.WorkPreview{Target: t.Form.Organization.Name}
	basis := t.Value.Frozen
	var routes []any
	switch q.Action {
	case "SUBMIT":
		basis = t.submission(p)
		routes = t.reviewers(p, 1)
	case "APPROVE", "REASSIGN", "RETURN":
		routes = t.reviewers(p, t.Value.Step)
	}
	a := t.Actor
	p.Proof = orgDigest(accessPrincipal(a), a.BookID, a.Choice.Revision(), t.Guard, t.team.Catalog.Version, t.history.rows,
		t.workData, basis, routes, p.Reviewers, p.Issue, q.CaseId, q.ExecutionVersion, q.Action, q.Reason, q.RequestKey)
	return p, basis
}

// reviewers 仅展示唯一实际办理人，歧义、空缺或回避不返回候选名单。
func (t *ticket) reviewers(p *api.WorkPreview, start int32) []any {
	r := t.rule()
	if r == nil {
		return nil
	}
	p.RuleId = r.row.ID
	var facts []any
	for i := start; i <= int32(len(r.rule.Nodes)); i++ {
		c, err := t.selected(i)
		if err != nil {
			p.Issue = err.Error()
			facts = append(facts, p.Issue)
			break
		}
		facts = append(facts, c)
		p.Reviewers = append(p.Reviewers, t.describe(c.Assignee))
	}
	return facts
}

// submission 不完整草稿只展示缺件，不能进入待办。
func (t *ticket) submission(p *api.WorkPreview) flow.Basis {
	a, r := t.Form.Organization, t.rule()
	if _, ok := t.material(); !ok {
		p.Missing = append(p.Missing, "核准材料")
	}
	if !orgText(a.Name) || !orgText(a.Code) || !orgText(a.Reason) {
		p.Missing = append(p.Missing, "名称、编码和事由")
	}
	at, err := orgclock.Start(a.EffectiveOn, t.history.zone)
	if err != nil || a.EffectiveOn < t.history.today {
		p.Missing = append(p.Missing, "有效生效日")
	} else if !t.proposed() {
		p.Missing = append(p.Missing, "有效组织关系及唯一编码")
	}
	t.sourceIssue(p)
	if r == nil {
		p.Missing = append(p.Missing, "有效审批规则")
		return flow.Basis{}
	}
	return flow.Basis{RuleID: r.row.ID, Steps: int32(len(r.rule.Nodes)), Digest: orgDigest(t.Form, t.Evidence, t.Scope, r.rule), EffectiveAt: at.UTC().Truncate(time.Second)}
}

// proposed 在内存模拟组织路径，不分配真实 Holo 编号。
func (t *ticket) proposed() bool {
	a, h := t.Form.Organization, t.history
	view, err := orgperiod.At(h.rows, h.root, a.EffectiveOn)
	if err != nil || view[a.ParentId].Status != "ON" || !t.structureAllowed() {
		return false
	}
	h.rows = slices.Clone(h.rows)
	x := orgRequest{orgHistory: h, previous: view[a.OrgId]}
	if !t.stillOriginal(x.previous) || t.leaderCheck(t.Form) != nil {
		return false
	}
	if a.Action == "MOVE" && (x.previous.Name != a.Name || x.previous.LeaderID != a.LeaderId) {
		return false
	}
	if err = x.prepareNode(a); err != nil {
		return false
	}
	return proposedTree(x, a, view)
}

// instructionKey 同一原单修订只允许一个执行效果。
func (t *ticket) instructionKey() string {
	return fmt.Sprintf("wf-%d-%d-%d", t.Actor.TenantID, t.Actor.BookID, t.row.ID)
}

// existing 已受理的表单先校验动作再接受草稿变动。
func (x *workSession) existing(q *api.WorkAction) (*ticket, error) {
	t, _, err := x.find(q.CaseId, 0)
	if err != nil {
		return nil, err
	}
	if !t.visible() || !slices.Contains(t.actions(), q.Action) {
		return nil, ErrForbidden
	}
	if q.Action == "SAVE" {
		return t, t.fill(q.Form)
	}
	if q.Form != nil {
		return nil, ErrInvalid
	}
	return t, nil
}

// acceptForm 只接收本人核准范围内的材料。
func (t *ticket) acceptForm(f *api.WorkForm) error {
	if err := t.leaderCheck(f); err != nil {
		return err
	}
	t.Form, t.Evidence = f, ""
	if !t.owner() {
		return ErrForbidden
	}
	if f.EvidenceId != "" {
		v, ok := t.files[f.EvidenceId]
		if !ok || v.Business != f.Business || v.Object != f.ObjectId {
			return ErrForbidden
		}
		t.Evidence = orgDigest(v)
	}
	return nil
}

// proposedTree 模拟新增编号，检查重名和时间重叠。
func proposedTree(x orgRequest, a *api.OrgApproval, view map[uint32]orgperiod.Node) bool {
	h := x.orgHistory
	if a.Action == "CREATE" {
		for _, n := range h.rows {
			if n.ID >= x.next.ID {
				x.next.ID = n.ID + 1
			}
		}
	}
	for _, n := range view {
		if n.ID != a.OrgId && (strings.EqualFold(n.Code, a.Code) || n.ParentID == a.ParentId && n.Name == a.Name) {
			return false
		}
	}
	return orgperiod.Validate(append(x.rows, x.next), h.root) == nil
}

// structureAllowed 提交时排除自身目标，已获准的原单按修订核验。
func (t *ticket) structureAllowed() bool {
	var own int64
	if t.row != nil {
		own = t.row.ID
	}
	return t.history.structuralChecks(t.ctx, t.Form.Organization, own)
}

// sourceIssue 提供不泄露其他业务内容的缺失说明。
func (t *ticket) sourceIssue(p *api.WorkPreview) {
	if structural(t.Form.Business) && !t.history.source.completeFacts() {
		p.Missing = append(p.Missing, "组织引用资料待核实")
	}
}

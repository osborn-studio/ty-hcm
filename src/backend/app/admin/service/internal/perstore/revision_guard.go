// 原单退审只关闭当前修订，另开未送稿，不在这里改动原件、来源或在办记录。
package perstore

import (
	"math"
	"strings"

	// 仅读取既有行和调用方已核验的流程值。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// revisionGuard 由调用方在锁内核对命令、授权、当前经办及冻结依据后提供。
type revisionGuard struct {
	record    *ent.HcmCase     // 当前人事原单，关联改动和独立核对不从这里重开。
	row       *ent.HcmRevision // 本次决定针对的已送审修订。
	currentID int64            // 从原单当前办理记录独立取得的修订行号。
	progress  flow.Revision    // 按原件还原的审批进度，保留原经办和提交身份。
	owner     flow.Actor       // 当前有权接收新稿的经办人，可以是已核验的接手人。
}

// revisionChange 只描述一次完整迁移，拒绝时不返回任何可用部分。
type revisionChange struct {
	closed        flow.Revision // 本次关闭的审批进度，保留原冻结依据。
	draft         flow.Revision // 未提交的后继，不能沿用原审批任务或采用来源。
	previousID    int64         // 新稿的直接前序行，也是唯一可退本次来源及新增预留的修订。
	keepExclusion bool          // 入职从发起起仍挡重入，其他原申请退审后不再占用在办限制。
}

// redraft 仅处理批准前的退回、撤回及无人终止审批，执行终止须另单处理。
func (g revisionGuard) redraft(c flow.Decision) (revisionChange, error) {
	// 先核对当前修订和动作边界。
	if err := g.checkRevision(c); err != nil {
		return revisionChange{}, err
	}
	// 复用原流程核验权限、提交绑定、窗口版本、待办代次、处理人及理由。
	move, err := per.MoveApproval(g.progress, c, false)
	// 审批被拒绝时不产生后继。
	if err != nil {
		return revisionChange{}, err
	}
	// 系统为现经办另开新稿，后继号及溢出检查仍由固定流程负责。
	v := move.Next
	next, err := flow.Decide(v, flow.Decision{Action: "REVISE", Actor: g.owner, Authorized: c.Authorized, Number: v.Number, ExpectedVersion: v.Version})
	// 建稿失败也不能单独交出关闭结果。
	if err != nil {
		return revisionChange{}, err
	}
	return revisionChange{closed: v, draft: next, previousID: g.row.ID, keepExclusion: g.row.FormKey == draftFormKey}, nil
}

// checkRevision 按原单和当前指针双重限定目标，旧窗口不能改变已推进的单据。
func (g revisionGuard) checkRevision(c flow.Decision) error {
	r, d, v := g.row, g.record, g.progress
	// 只接收可按原单版本推进的人事修订。
	if !draftStored(r) || d == nil || d.BusinessCode != "PER" || d.Version < 1 || d.Version == math.MaxInt64 {
		return flow.ErrInvalid
	}
	// 同号异行、跨单、跨账套及与服务端还原进度不符的输入全部拒绝。
	if !g.matchesRevision() {
		return flow.ErrConflict
	}
	// 已终结的审批和已封止的执行都不能借此重开。
	if c.Terminated || (v.State != "PENDING" && v.State != "BLOCKED") || v.Step < 1 || v.Step > v.Frozen.Steps || v.Generation < 1 {
		return flow.ErrState
	}
	// 核实原件后才允许按动作判定。
	if err := g.checkOriginal(); err != nil {
		return err
	}
	return g.checkReturn(c)
}

// matchesRevision 同时比对原单、当前行及审批进度，不能只凭业务修订号判定。
func (g revisionGuard) matchesRevision() bool {
	r, d, v := g.row, g.record, g.progress
	// 关联改动和原单可能有相同的修订号，须逐层验证归属。
	return d.ID == r.CaseID && d.TenantID == r.TenantID && d.BookID == r.BookID && g.currentID == r.ID &&
		d.CurrentNo == r.RevisionNo && v.Number == r.RevisionNo && v.Version == r.Version && v.State == r.ApprovalState
}

// checkOriginal 校验原件引用及提交时身份，不把接手人的信息回填给原修订。
func (g revisionGuard) checkOriginal() error {
	r, v := g.row, g.progress
	// 缺少实际送审依据的稿件不得按审批退回。
	if !revisionForm(r) || r.SubmittedAt == nil || r.SubmittedAt.IsZero() || r.AcceptNo == nil || strings.TrimSpace(*r.AcceptNo) == "" ||
		r.FlowRuleID == nil || v.Frozen.RuleID < 1 || strings.TrimSpace(v.Frozen.Digest) == "" || !draftObject(r.Snapshot) {
		return flow.ErrInvalid
	}
	// 先验完整原身份，再比对冻结进度，避免把越界成员号截断。
	owner, err := draftOwner(DraftEdit{OwnerKey: v.Owner.PersonKey}, r)
	// 非法成员号不能用于回避判断。
	if err != nil {
		return err
	}
	// 提交绑定与现经办分开，撤回时由固定流程核对原提交人。
	if v.Owner != owner || *r.FlowRuleID != v.Frozen.RuleID || r.SubmitterBindingID == nil || *r.SubmitterBindingID != v.Submitter.BindingID {
		return flow.ErrConflict
	}
	return nil
}

// revisionForm 限定原申请表单，首稿没有前序，续稿必须指向另一份已存修订。
func revisionForm(r *ent.HcmRevision) bool {
	// 沿用现行入职、异动和离职表单，不放行未知类型。
	switch r.FormKey {
	case draftFormKey, "term", "transfer", "secondment", "exit", "profile":
	default:
		return false
	}
	// 修订行号只用于关联，不假设其按业务修订号连续。
	if r.FormVersion != draftFormVersion || r.RevisionNo < 1 {
		return false
	}
	// 首稿不能有前序，后续修订不能自指。
	if r.RevisionNo == 1 {
		return r.PreviousID == nil
	}
	return r.PreviousID != nil && *r.PreviousID > 0 && *r.PreviousID != r.ID
}

// checkReturn 撤回不依赖审批人，普通退回和无人终止都要核对当前节点的重查范围。
func (g revisionGuard) checkReturn(c flow.Decision) error {
	// 禁止批准、重派、直接重送和其他动作走退审路径。
	switch c.Action {
	case "WITHDRAW":
		return nil
	case "RETURN", "EXCEPTION_RETURN":
	default:
		return flow.ErrState
	}
	// 终止审批只适用于受阻节点，普通退回只适用于待审批节点。
	if (c.Action == "EXCEPTION_RETURN") != (g.progress.State == "BLOCKED") {
		return flow.ErrState
	}
	// 人员回避和候选资格以冻结规则及本次授权为准。
	if int64(c.Route.TenantID) != g.row.TenantID || c.Route.BookID != g.row.BookID || c.Route.BusinessCode != g.record.BusinessCode {
		return flow.ErrConflict
	}
	return g.checkException(c)
}

// checkException 独立处置仅在原规则复查仍无合格人时成立，不能用解析异常替代无人。
func (g revisionGuard) checkException(c flow.Decision) error {
	// 普通退回由固定流程复核指派人。
	if c.Action != "EXCEPTION_RETURN" {
		return nil
	}
	// 历次经办、本人及代理回避由调用方核权，这里再核已知的三方身份。
	if key := c.Actor.PersonKey; key == g.owner.PersonKey || key == g.progress.Owner.PersonKey || key == g.progress.Submitter.PersonKey {
		return flow.ErrForbidden
	}
	// 复核时以原始经办及提交人覆盖外部路由值，存在候选或歧义都不能终止。
	c.Route.OwnerKey, c.Route.SubmitterKey = g.progress.Owner.PersonKey, g.progress.Submitter.PersonKey
	switch _, err := flow.Resolve(c.Route); err {
	case flow.ErrNoApprover, flow.ErrForbidden:
		return nil
	case nil:
		return flow.ErrState
	default:
		return err
	}
}

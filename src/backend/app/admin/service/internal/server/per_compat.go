// 人事旧入口只判定准入。输入取自服务端已核事实，不从请求头推断授权或历史身份。
package server

import (
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
)

// perCompatResult 区分拒绝、暂停和限定用途，不代表已经执行或写入。
type perCompatResult string

const (
	perCompatDenied   perCompatResult = "DENIED"   // 无权、请求不安全或非本组操作。
	perCompatDisabled perCompatResult = "DISABLED" // 验权后明确停用，禁止进入旧处理器。
	perCompatConflict perCompatResult = "CONFLICT" // 版本冲突或同键异义。
	perCompatHold     perCompatResult = "HOLD"     // 缺少原依据或结果待核，保持原占用。
	perCompatRead     perCompatResult = "READ"     // 仅查看旧稿。
	perCompatVoid     perCompatResult = "VOID"     // 仅丢弃本人的未提交稿。
	perCompatLookup   perCompatResult = "LOOKUP"   // 仅回读获权的原受理结果。
	perCompatFinish   perCompatResult = "COMPLETE" // 沿原批准和指令完结。
	perCompatWithdraw perCompatResult = "WITHDRAW" // 正常撤回。
	perCompatClose    perCompatResult = "CLOSE"    // 有依据关闭受阻单。
)

// perCompatOperation 按生成的完整操作名区分直接准入和存量命令域，空域不允许回查。
func perCompatOperation(op string) (perCompatResult, string) {
	switch op {
	// 来源草稿停写，旧稿仍分别核读与丢弃。
	case admin.OperationEnterprisePersonnelCreatePersonnelDraft:
		return perCompatDisabled, "PER_DRAFT_CREATE"
	case admin.OperationEnterprisePersonnelSavePersonnelDraft:
		return perCompatDisabled, "PER_DRAFT_SAVE"
	case admin.OperationEnterprisePersonnelReadPersonnelDraft:
		return perCompatRead, ""
	case admin.OperationEnterprisePersonnelVoidPersonnelDraft:
		return perCompatVoid, "PER_DRAFT_VOID"
	// 预览和查重均没有可借用的受理命令。
	case admin.OperationEnterprisePersonnelPreviewPersonnelDraft,
		admin.OperationEnterprisePersonnelMatchPersonnel, admin.OperationEnterprisePersonnelPendingPersonnel:
		return perCompatDisabled, ""
	}
	// 其他旧写按异动和规则区分，不能按操作前缀猜测。
	return perCompatChange(op)
}

// perCompatChange 沿用旧工作流的命令域，五种异动由原请求摘要进一步区分。
func perCompatChange(op string) (perCompatResult, string) {
	switch op {
	// 旧异动来源式新建共用同一个受理动作。
	case admin.OperationEnterprisePersonnelCreatePersonnelTerm, admin.OperationEnterprisePersonnelCreatePersonnelTransfer,
		admin.OperationEnterprisePersonnelCreatePersonnelSecondment, admin.OperationEnterprisePersonnelCreatePersonnelExit,
		admin.OperationEnterprisePersonnelCreatePersonnelResolution:
		return perCompatDisabled, "WF_PER_TERM_CREATE"
	}
	// 旧发布只能按原表单回读已发布的版本。
	return perCompatPublication(op)
}

// perCompatPublication 与原发布入口的七个表单逐一对应，未知操作不获兼容资格。
func perCompatPublication(op string) (perCompatResult, string) {
	// 沿用原表单与命令的对应关系，支援使用历史辅助任职命令。
	code := map[string]string{
		admin.OperationEnterprisePersonnelPublishPersonnelHistoryRule:    "WF_PER_HISTORY_RULE",
		admin.OperationEnterprisePersonnelPublishPersonnelResolutionRule: "WF_PER_RESOLUTION_RULE",
		admin.OperationEnterprisePersonnelPublishPersonnelExitRule:       "WF_PER_EXIT_RULE",
		admin.OperationEnterprisePersonnelPublishPersonnelSecondmentRule: "WF_PER_AUX_RULE",
		admin.OperationEnterprisePersonnelPublishPersonnelTransferRule:   "WF_PER_TRANSFER_RULE",
		admin.OperationEnterprisePersonnelPublishPersonnelTermRule:       "WF_PER_TERM_RULE",
		admin.OperationEnterprisePersonnelPublishPersonnelRule:           "WF_PER_RULE",
	}[op]
	// 未列入本组的入口不得借用旧受理。
	if code == "" {
		return perCompatDenied, ""
	}
	return perCompatDisabled, code
}

// perCompatDraft 由旧稿归属与请求校验提供，不接收可编辑内容。
type perCompatDraft struct {
	owned     bool   // 当前绑定、企业账套、来源及本人旧稿的当前修订已核一致。
	state     string // 原修订审批状态。
	version   int64  // 原稿当前版本。
	expected  int64  // 旧请求所见版本。
	confirmed bool   // 仅丢弃动作允许并要求明确确认。
}

// perCompatEntry 直接入口先核当前完整动作权限，不能凭已有命令恢复停用操作。
func perCompatEntry(op string, authorized bool, draft perCompatDraft) perCompatResult {
	// 验权不通过时不透露停用或原稿状态。
	if !authorized {
		return perCompatDenied
	}
	// 只有两种旧稿动作需要检查原稿，其他操作在此止步。
	kind, _ := perCompatOperation(op)
	if kind != perCompatRead && kind != perCompatVoid {
		return kind
	}
	return draft.admit(kind)
}

// admit 允许本人按旧版本回读当前稿或作废稿，丢弃仅限未提交的准确版本。
func (d perCompatDraft) admit(kind perCompatResult) perCompatResult {
	// 读与丢弃的确认语义不可互换。
	if !d.owned || d.confirmed != (kind == perCompatVoid) {
		return perCompatDenied
	}
	// 已提交、未来版本或缺版本均不走旧稿。
	if d.state != "DRAFT" && d.state != "VOID" || d.expected <= 0 || d.expected > d.version {
		return perCompatConflict
	}
	// 并发更新后不能依据旧页确认丢弃。
	if kind == perCompatVoid && (d.state != "DRAFT" || d.expected != d.version) {
		return perCompatConflict
	}
	return kind
}

// perCompatReceipt 只用于专用存量回查，与直接入口隔离。
type perCompatReceipt struct {
	operation string       // 从原单及来源核实的完整旧操作，不能仅凭共用命令域推断。
	saved     flow.Request // 已受理的原命令及规范化摘要。
	frozen    bool         // 原受理、冻结依据及结果引用已核实对应。
}

// matches 旧调动另有承接命令，不能用于其他异动或重新接手。
func (r perCompatReceipt) matches(op string) bool {
	// 先核原操作，防止共用异动命令域时串单。
	if op != r.operation {
		return false
	}
	// 调动承接单只认原登记动作。
	if op == admin.OperationEnterprisePersonnelCreatePersonnelTransfer && (r.saved.ActionCode == "WF_PER_TRANSFER_TAKE" || r.saved.ActionCode == "PER_TRANSFER_TAKE") {
		return true
	}
	// 未登记命令的旧只读操作没有受理结果。
	_, code := perCompatOperation(op)
	return code != "" && code == r.saved.ActionCode || code == "WF_PER_TERM_CREATE" && r.saved.ActionCode == "PER_TERM_CREATE"
}

// lookup 复用工作流的主体、请求键及内容校验，成功时也只允许回查。
func (r perCompatReceipt) lookup(op string, current flow.Request, readable bool) perCompatResult {
	// 仅在当前范围仍可读时核对历史受理。
	if !readable || !r.matches(op) {
		return perCompatDenied
	}
	// 同键异义报冲突，错主体或无效请求不透露依据。
	switch flow.Replay(r.saved, current, readable) {
	case flow.ErrConflict:
		return perCompatConflict
	case nil:
		// 无法证明冻结记录时不得补造或重投。
		if !r.frozen {
			return perCompatHold
		}
		return perCompatLookup
	default:
		return perCompatDenied
	}
}

// perCompatCase 由专用兼容处理提供同一原单的锁内事实，不重选规则或改派任务。
type perCompatCase struct {
	frozen     bool   // 原受理、修订、原授权与冻结规则均已核实，未转入新任务池。
	handlers   int    // 有效承接人数。
	unapplied  bool   // 已核未生效且无结果不明或在途的旧尝试。
	approval   string // 原审批状态。
	execution  string // 原执行状态，空值表示未生成指令。
	submitter  bool   // 当前办理人仍是原提交绑定。
	closeProof bool   // 独立处置资格、合法事由、旧尝试封止与当前受阻证据已核。
}

// settle 只给出可走的旧单收尾动作，授权覆盖当前办理人和本次动作。
func (c perCompatCase) settle(action string, authorized bool) perCompatResult {
	// 撤权优先。
	if !authorized {
		return perCompatDenied
	}
	// 缺依据、非唯一承接或结果未知时保持原状。
	if !c.frozen || c.handlers != 1 || !c.unapplied {
		return perCompatHold
	}
	// 完结、撤回和独立关闭各自核前态，禁止新送审或重派。
	switch {
	case action == "COMPLETE" && c.approval == "APPROVED" && c.execution == "READY":
		return perCompatFinish
	case action == "WITHDRAW" && c.submitter && c.execution == "" && (c.approval == "PENDING" || c.approval == "BLOCKED"):
		return perCompatWithdraw
	case action == "CLOSE" && c.approval == "APPROVED" && c.execution == "BLOCKED" && c.closeProof:
		return perCompatClose
	}
	return perCompatDenied
}

// 业务指令与回执。调用方先持久化尝试或终止意图，提交后才联系业务域。
package flow

import (
	"encoding/hex"
	"math"
	"strings"
	"time"
)

// Effect 是业务域与审批方共享的不变关联依据。
type Effect struct {
	TenantID       uint32 // 企业。
	BookID         int64  // 账套。
	InstructionKey string // 原指令号。
	HandlerCode    string // 处理方。
	EffectKey      string // 原批准事项的唯一义务标识。
	InputDigest    string // 原批准输入摘要。
}

// Execution 保存一个批准修订的执行状态，与审批决定分开。
type Execution struct {
	Identity           Effect    // 不可变的关联依据。
	State              string    // 执行状态。
	Version            int64     // 当前版本。
	AttemptNo          int32     // 实际登记的最近尝试序号。
	DueAt              time.Time // 约定执行时刻。
	InitiatorKey       string    // 已核实的发起人自然人键。
	TerminateCommandID int64     // 终止意图命令，非零即禁止恢复。
	ReceiptKey         string    // 成功回执号。
	ResultRef          string    // 业务事实版本引用。
	EvidenceRef        string    // 原因或未生效、封止证明。
	IssueCode          string    // 受阻原因。
}

// Command 中的资格、权限和证据来自受控查询。
type Command struct {
	Action          string    // DISPATCH、RESTORE 或 TERMINATE。
	ExpectedVersion int64     // 写入前核验的版本。
	At              time.Time // 数据库时刻。
	Authorized      bool      // 处置主体有权发起该动作。
	InitiatorKey    string    // 当前核实的发起人自然人键。
	Eligible        bool      // 原批准、发起范围、服务身份和依赖均有效。
	Permanent       bool      // 原资格或依据确已永久失效。
	CommandID       int64     // 终止请求标识。
	Reason          string    // 终止原因，交由审计同事务保存。
	EvidenceRef     string    // 终止依据。
}

// Receipt 表示业务域按原指令查实的处理结果。
type Receipt struct {
	Identity    Effect // 请求关联依据。
	AttemptNo   int32  // 本次核实的尝试。
	Outcome     string // APPLIED、UNKNOWN、NOT_APPLIED 或 TERMINATED。
	ReceiptKey  string // 业务成功凭据。
	ResultRef   string // 业务事实引用。
	EvidenceRef string // 封止或不可再执行的权威凭据。
	Sealed      bool   // 未生效尝试已封止，终止时须为全指令封止。
}

// validDigest 要求仓储提交摘要而不是原文。
func validDigest(value string) bool {
	// 拒绝非定长输入。
	if len(value) != 64 {
		return false
	}
	// 校验摘要的十六进制编码。
	_, err := hex.DecodeString(value)
	return err == nil
}

// valid 仅处理具备稳定业务标识和发起依据的指令。
func (e Execution) valid() bool {
	k := e.Identity
	return k.TenantID > 0 && k.BookID > 0 && present(k.InstructionKey, 64) && present(k.HandlerCode, 64) &&
		present(k.EffectKey, 128) && validDigest(k.InputDigest) && present(e.InitiatorKey, 64) &&
		!e.DueAt.IsZero() && e.Version > 0 && e.Version < math.MaxInt64 && e.AttemptNo >= 0
}

// Execute 返回准备持久化的下一状态。只有从 READY 进入 CHECKING 的新尝试可提交后投递。
func Execute(e Execution, c Command) (Execution, error) {
	// 命令须具备当前权限和目标版本。
	if err := e.check(c); err != nil {
		return e, err
	}
	// 同一版本只能产生一种成功迁移。
	next, err := executeAction(e, c)
	return e.progress(next, err)
}

// progress 命令和回执共享相同的条件更新方式。
func (e Execution) progress(next Execution, err error) (Execution, error) {
	// 拒绝时不得修改原状态。
	if err != nil {
		return e, err
	}
	next.Version++
	return next, nil
}

// check 核权并核实当前命令没有过期。
func (e Execution) check(c Command) error {
	// 操作者经服务端核实。
	if !c.Authorized {
		return ErrForbidden
	}
	// 拒绝非法指令或缺失时钟。
	if !e.valid() || c.At.IsZero() {
		return ErrInvalid
	}
	// 一个版本只能成功办理一次。
	if c.ExpectedVersion != e.Version {
		return ErrConflict
	}
	// 已登记终止意图后只能核对证明。
	if e.TerminateCommandID != 0 {
		return ErrState
	}
	return nil
}

// executeAction 待核、终止和成功指令不接受任何再次执行命令。
func executeAction(e Execution, c Command) (Execution, error) {
	// 待执行指令只支持登记新尝试。
	if e.State == "READY" && c.Action == "DISPATCH" {
		return dispatch(e, c)
	}
	// 其他命令只支持处置受阻记录。
	if e.State != "BLOCKED" {
		return e, ErrState
	}
	return onBlocked(e, c)
}

// onBlocked 检查恢复或终止的前提。
func onBlocked(e Execution, c Command) (Execution, error) {
	// 受阻记录先前发送过时必须留有不可再生效证明。
	if e.AttemptNo > 0 && !present(e.EvidenceRef, 64) {
		return e, ErrInvalid
	}
	// 终止与恢复在一份版本上互斥。
	switch c.Action {
	case "TERMINATE":
		return terminate(e, c)
	case "RESTORE":
		return restore(e, c)
	}
	return e, ErrState
}

// eligible 恢复和实际尝试分别复验资格及原自然人身份。
func (e Execution) eligible(c Command) bool {
	return c.Eligible && !c.Permanent && c.InitiatorKey == e.InitiatorKey
}

// restore 不允许继任者继承原批准。
func restore(e Execution, c Command) (Execution, error) {
	// 重新授权后校验原发起人、服务身份及业务依赖。
	if !e.eligible(c) {
		return e, ErrForbidden
	}
	e.State, e.IssueCode = "READY", ""
	return e, nil
}

// dispatch 先记录尝试并提交。崩溃后只查原指令，不能自动补发。
func dispatch(e Execution, c Command) (Execution, error) {
	// 不得提前执行。
	if c.At.Before(e.DueAt) {
		return e, ErrState
	}
	// 依赖或授权失效时保留批准和原指令。
	if !e.eligible(c) {
		e.State, e.IssueCode = "BLOCKED", "FLOW_DEPENDENCY"
		return e, nil
	}
	// 只有真实进入核对状态才推进尝试号。
	if e.AttemptNo == math.MaxInt32 {
		return e, ErrInvalid
	}
	e.AttemptNo++
	e.State, e.IssueCode, e.EvidenceRef = "CHECKING", "", ""
	return e, nil
}

// terminate 曾经投递过时先保留原未生效证据，等待处理方按指令封止。
func terminate(e Execution, c Command) (Execution, error) {
	// 临时失权只允许等待原资格恢复。
	if !c.Permanent {
		return e, ErrForbidden
	}
	// 核对终止原因及可复查依据。
	if c.CommandID <= 0 || !present(strings.TrimSpace(c.Reason), 500) || !present(c.EvidenceRef, 64) {
		return e, ErrInvalid
	}
	// 原因和依据随终止命令留痕。
	e.TerminateCommandID = c.CommandID
	// 未尝试投递的指令允许在本地提交终止。
	if e.AttemptNo == 0 {
		e.State, e.EvidenceRef, e.IssueCode = "TERMINATED", c.EvidenceRef, ""
	}
	return e, nil
}

// ApplyReceipt 校验原指令及尝试号。重放或未知不递增业务版本。
func ApplyReceipt(e Execution, r Receipt) (Execution, error) {
	// 不接收跨企业、跨业务及早先尝试的迟到结果。
	if !e.valid() || e.AttemptNo <= 0 {
		return e, ErrInvalid
	}
	// 不匹配的旧尝试交由调用方登记异常。
	if r.Identity != e.Identity || r.AttemptNo != e.AttemptNo {
		return e, ErrConflict
	}
	// 已成功仅回读相同回执，不用新结果覆盖旧事实。
	if e.State == "APPLIED" {
		return replaySuccess(e, r)
	}
	return reconcilePending(e, r)
}

// reconcilePending 只允许待核或封止中的指令取得核对结果。
func reconcilePending(e Execution, r Receipt) (Execution, error) {
	sealing := e.State == "BLOCKED" && e.TerminateCommandID > 0
	// 其他终态不能继续处理。
	if !sealing && e.State != "CHECKING" {
		return e, ErrState
	}
	// 查无结果只更新外部核对事件，执行状态继续保持。
	if r.Outcome == "UNKNOWN" {
		return e, nil
	}
	next, err := reconcile(e, r, sealing)
	return e.progress(next, err)
}

// replaySuccess 新回执与已记录业务事实冲突时转人工核对。
func replaySuccess(e Execution, r Receipt) (Execution, error) {
	// 原成功结果只接受相同凭据。
	if r.Outcome == "APPLIED" && r.ReceiptKey == e.ReceiptKey && r.ResultRef == e.ResultRef {
		return e, nil
	}
	return e, ErrConflict
}

// reconcile 核对权威证明，发现终止前业务已成功时仅补成功凭据。
func reconcile(e Execution, r Receipt, sealing bool) (Execution, error) {
	// 权威回执说明原指令已经成功。
	if r.Outcome == "APPLIED" {
		return applied(e, r)
	}
	// 业务域须同时证明未生效和已封止。
	if !r.Sealed || !present(r.EvidenceRef, 64) {
		return e, ErrInvalid
	}
	return applySeal(e, r, sealing)
}

// applySeal 区分尝试级别和指令级别的封止证明。
func applySeal(e Execution, r Receipt, sealing bool) (Execution, error) {
	// 处理方已经永久封止整个指令。
	if sealing && r.Outcome == "TERMINATED" {
		e.State, e.EvidenceRef, e.IssueCode = "TERMINATED", r.EvidenceRef, ""
		return e, nil
	}
	// 仅封止当前尝试，仍可在修复依赖后恢复。
	if !sealing && r.Outcome == "NOT_APPLIED" {
		e.State, e.EvidenceRef, e.IssueCode = "BLOCKED", r.EvidenceRef, "FLOW_NOT_APPLIED"
		return e, nil
	}
	return e, ErrState
}

// applied 以原指令的成功凭据确认生效。
func applied(e Execution, r Receipt) (Execution, error) {
	// 成功回执必须同时提供可定位业务版本的依据。
	if !present(r.ReceiptKey, 128) || !present(r.ResultRef, 128) {
		return e, ErrInvalid
	}
	e.State, e.ReceiptKey, e.ResultRef, e.IssueCode = "APPLIED", r.ReceiptKey, r.ResultRef, ""
	return e, nil
}

// PersonnelExecutionBasis 由人事事务从原批准和当前指令装配的签署依据。
type PersonnelExecutionBasis = personnelExecutionBasis

// PersonnelExecutionReview 仅接收锁内复核的资料和权威回执。
type PersonnelExecutionReview = personnelExecutionReview

// ResolvePersonnelExecution 复用已验证的回查、受阻及关闭判定。
func ResolvePersonnelExecution(e Execution, p PersonnelExecutionReview) (Execution, error) {
	return resolvePersonnelExecution(e, p)
}

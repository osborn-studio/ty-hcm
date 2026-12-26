// 只用合成的旧请求和授权事实核对兼容准入，不发请求也不办理业务。
package server

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// per0018Prefix 按旧管理端契约构造完整方法名，避免与其他服务同名方法混用。
const per0018Prefix = "/admin.service.v1.EnterprisePersonnel/"

// TestPER0018LegacyAdmission 分开验证旧入口、新写禁令、原命令回查和专用收尾。
func TestPER0018LegacyAdmission(t *testing.T) {
	stopped := per0018Stopped()
	// 独立清单不能漏项，逐口核对原注册操作及其命令域。
	if len(stopped) != 17 {
		t.Fatalf("停用操作数为 %d", len(stopped))
	}
	// 每个操作分别核对授权前后及是否有旧受理可查。
	for name, code := range stopped {
		t.Run(name, func(t *testing.T) {
			per0018CheckRPC(t, name, code, perCompatDisabled)
		})
	}
	// 其余旧入口不能冒领准入，收尾也不得借停用操作重办。
	t.Run("OtherOperations", per0018Other)
	t.Run("Draft", per0018Draft)
	t.Run("FrozenLookup", per0018Lookup)
	t.Run("Settlement", per0018Settlement)
}

// per0018Stopped 固定旧契约中的停用集合及对应历史命令，空串表示从未立命令。
func per0018Stopped() map[string]string {
	return map[string]string{
		// 草稿预览、查重、待核都不能冒充原受理。
		"CreatePersonnelDraft": "PER_DRAFT_CREATE", "SavePersonnelDraft": "PER_DRAFT_SAVE",
		"PreviewPersonnelDraft": "", "MatchPersonnel": "", "PendingPersonnel": "",
		// 五类异动共用命令域，必须另核原操作。
		"CreatePersonnelTerm": "WF_PER_TERM_CREATE", "CreatePersonnelTransfer": "WF_PER_TERM_CREATE",
		"CreatePersonnelSecondment": "WF_PER_TERM_CREATE", "CreatePersonnelExit": "WF_PER_TERM_CREATE",
		"CreatePersonnelResolution": "WF_PER_TERM_CREATE",
		// 七项发布分表单核对，支援沿用旧命令名。
		"PublishPersonnelHistoryRule": "WF_PER_HISTORY_RULE", "PublishPersonnelResolutionRule": "WF_PER_RESOLUTION_RULE",
		"PublishPersonnelExitRule": "WF_PER_EXIT_RULE", "PublishPersonnelSecondmentRule": "WF_PER_AUX_RULE",
		"PublishPersonnelTransferRule": "WF_PER_TRANSFER_RULE", "PublishPersonnelTermRule": "WF_PER_TERM_RULE",
		"PublishPersonnelRule": "WF_PER_RULE",
	}
}

// per0018Expect 仅比较内部判定，不输出请求和冻结内容。
func per0018Expect(t *testing.T, got, want perCompatResult) {
	t.Helper()
	// 错报停用和越权放行都视为失败。
	if got != want {
		t.Errorf("准入判定为 %q，预期 %q", got, want)
	}
}

// per0018CheckRPC 验证直接入口不可被回查资格替代。
func per0018CheckRPC(t *testing.T, name, code string, want perCompatResult) {
	t.Helper()
	op, draft := per0018Prefix+name, per0018Owned()
	// 即使带有可操作的旧稿，验权仍在停用和旧稿分支之前。
	draft.confirmed = want == perCompatVoid
	per0018Expect(t, perCompatEntry(op, false, draft), perCompatDenied)
	per0018Expect(t, perCompatEntry(op, true, draft), want)
	// 旧协议的无命令操作即使借用真实命令域也不能回查。
	lookup := perCompatLookup
	if code == "" {
		code, lookup = "PER_DRAFT_CREATE", perCompatDenied
	}
	// 原受理只能返回已授权结果，撤权后同一请求亦拒绝。
	receipt := per0018Receipt(op, code)
	per0018Expect(t, receipt.lookup(op, receipt.saved, true), lookup)
	per0018Expect(t, receipt.lookup(op, receipt.saved, false), perCompatDenied)
}

// per0018Other 逐一排除其余已注册操作，拒绝伪服务、短名、拼接及无名请求。
func per0018Other(t *testing.T) {
	expected := per0018Stopped()
	expected["ReadPersonnelDraft"], expected["VoidPersonnelDraft"] = "", ""
	// 只在测试中复用旧路径映射，无需注册 HTTP 服务。
	for _, name := range perHTTPActions {
		// 从旧表核销清单，其余动作一律不能走兼容分支。
		if _, ok := expected[name]; ok {
			delete(expected, name)
			continue
		}
		per0018Expect(t, perCompatEntry(per0018Prefix+name, true, per0018Owned()), perCompatDenied)
	}
	if len(expected) != 0 {
		t.Fatalf("缺少旧操作 %v", expected)
	}
	// 伪造方法名或尾随路径不能落入读稿分支。
	for _, op := range []string{"", "ReadPersonnelDraft", "/other/ReadPersonnelDraft", per0018Prefix + "ReadPersonnelDraft/"} {
		per0018Expect(t, perCompatEntry(op, true, per0018Owned()), perCompatDenied)
	}
}

// per0018Owned 构造当前经办人的一份未提交旧稿。
func per0018Owned() perCompatDraft {
	return perCompatDraft{owned: true, state: "DRAFT", version: 3, expected: 3}
}

// per0018Draft 保留有权旧读及明确丢弃，拒绝跨人、已送审和未来版本。
func per0018Draft(t *testing.T) {
	per0018CheckRPC(t, "ReadPersonnelDraft", "", perCompatRead)
	per0018CheckRPC(t, "VoidPersonnelDraft", "PER_DRAFT_VOID", perCompatVoid)
	// 旧版只允许回读，丢弃必须核对当前版本并单独确认。
	d := per0018Owned()
	per0018DraftPair(t, d, perCompatRead, perCompatVoid)
	d.expected = 2
	per0018DraftPair(t, d, perCompatRead, perCompatConflict)
	d.expected = 4
	per0018DraftPair(t, d, perCompatConflict, perCompatConflict)
	// 零版本、非本人及送审后不能再操作，作废后只保留原读。
	d.expected = 0
	per0018DraftPair(t, d, perCompatConflict, perCompatConflict)
	d = per0018Owned()
	d.owned = false
	per0018DraftPair(t, d, perCompatDenied, perCompatDenied)
	per0018DraftState(t)
}

// per0018DraftPair 以同一份旧稿分别核验读与丢弃资格。
func per0018DraftPair(t *testing.T, d perCompatDraft, read, discard perCompatResult) {
	t.Helper()
	// 常规读取与显式丢弃分开判定。
	per0018Expect(t, perCompatEntry(per0018Prefix+"ReadPersonnelDraft", true, d), read)
	d.confirmed = true
	per0018Expect(t, perCompatEntry(per0018Prefix+"VoidPersonnelDraft", true, d), discard)
}

// per0018DraftState 禁止借读确认写入、静默丢弃或再丢弃。
func per0018DraftState(t *testing.T) {
	d := per0018Owned()
	per0018Expect(t, perCompatEntry(per0018Prefix+"VoidPersonnelDraft", true, d), perCompatDenied)
	d.confirmed = true
	per0018Expect(t, perCompatEntry(per0018Prefix+"ReadPersonnelDraft", true, d), perCompatDenied)
	// 已作废稿仍可按原契约回读，其他状态不归旧稿办理。
	d.confirmed, d.state = false, "VOID"
	per0018DraftPair(t, d, perCompatRead, perCompatConflict)
	d.state = "PENDING"
	per0018DraftPair(t, d, perCompatConflict, perCompatConflict)
}

// per0018Receipt 使用合成主体、对象及摘要构造服务端已核的历史命令。
func per0018Receipt(op, code string) perCompatReceipt {
	saved := flow.Request{TenantID: 1, BookID: 2, ActorKey: "bound-3", ActionCode: code,
		ObjectKey: "source:4", RequestKey: "request-5", Digest: strings.Repeat("a", 64)}
	return perCompatReceipt{operation: op, saved: saved, frozen: true}
}

// per0018Lookup 仅允许原动作、原绑定、原内容回读，不接受同命令域下另一入口。
func per0018Lookup(t *testing.T) {
	op := per0018Prefix + "CreatePersonnelTransfer"
	receipt := per0018Receipt(op, "WF_PER_TRANSFER_TAKE")
	per0018Expect(t, receipt.lookup(op, receipt.saved, true), perCompatLookup)
	// 调动承接不能挪给普通异动，异动共用命令也不能跨入口复用。
	receipt.operation = per0018Prefix + "CreatePersonnelTerm"
	per0018Expect(t, receipt.lookup(receipt.operation, receipt.saved, true), perCompatDenied)
	receipt.saved.ActionCode = "WF_PER_TERM_CREATE"
	per0018Expect(t, receipt.lookup(op, receipt.saved, true), perCompatDenied)
	other := receipt.saved
	other.TenantID++
	per0018Expect(t, receipt.lookup(receipt.operation, other, true), perCompatDenied)
	per0018Mismatch(t, receipt)
	// 缺失冻结证明或无有效原受理均无权返回结果。
	receipt.frozen = false
	per0018Expect(t, receipt.lookup(receipt.operation, receipt.saved, true), perCompatHold)
	receipt = per0018Receipt(op, "WF_PER_TERM_CREATE")
	receipt.saved.RequestKey = ""
	per0018Expect(t, receipt.lookup(op, receipt.saved, true), perCompatDenied)
}

// per0018Mismatch 撤权优先于摘要冲突，换绑或换账也不能探知原结果。
func per0018Mismatch(t *testing.T, r perCompatReceipt) {
	q := r.saved
	q.Digest = strings.Repeat("b", 64)
	per0018Expect(t, r.lookup(r.operation, q, true), perCompatConflict)
	per0018Expect(t, r.lookup(r.operation, q, false), perCompatDenied)
	// 即使内容一致也必须匹配企业、账套、绑定、对象与请求号。
	q = r.saved
	q.BookID++
	per0018Expect(t, r.lookup(r.operation, q, true), perCompatDenied)
	q = r.saved
	q.ActorKey = "other"
	per0018Expect(t, r.lookup(r.operation, q, true), perCompatDenied)
	q = r.saved
	q.ObjectKey = "other"
	per0018Expect(t, r.lookup(r.operation, q, true), perCompatConflict)
	q = r.saved
	q.RequestKey = "other"
	per0018Expect(t, r.lookup(r.operation, q, true), perCompatConflict)
}

// per0018Settlement 旧单只允许原授权完结、原提交人正常撤回或有依据关闭。
func per0018Settlement(t *testing.T) {
	c := perCompatCase{frozen: true, handlers: 1, unapplied: true, approval: "APPROVED", execution: "READY"}
	per0018SettlePair(t, c, "COMPLETE", perCompatFinish)
	per0018SettlePair(t, c, "WITHDRAW", perCompatDenied)
	per0018SettlePair(t, c, "REASSIGN", perCompatDenied)
	per0018Hold(t, c, "COMPLETE")
	// 只有原提交者能撤回未批单，已核准单不能降回审批。
	c.approval, c.execution = "PENDING", ""
	per0018SettlePair(t, c, "WITHDRAW", perCompatDenied)
	c.submitter = true
	per0018SettlePair(t, c, "WITHDRAW", perCompatWithdraw)
	per0018SettlePair(t, c, "COMPLETE", perCompatDenied)
	per0018Hold(t, c, "WITHDRAW")
	// 执行受阻须有合法关闭证据，不能改为再次执行。
	per0018Close(t)
}

// per0018Close 未知、已生效及缺少证据均不得关闭。
func per0018Close(t *testing.T) {
	c := perCompatCase{frozen: true, handlers: 1, unapplied: true, approval: "APPROVED", execution: "BLOCKED"}
	per0018SettlePair(t, c, "CLOSE", perCompatDenied)
	per0018SettlePair(t, c, "COMPLETE", perCompatDenied)
	c.closeProof = true
	per0018SettlePair(t, c, "CLOSE", perCompatClose)
	per0018Hold(t, c, "CLOSE")
	// 状态改变使旧关闭证据失去适用条件。
	for _, state := range []string{"CHECKING", "APPLIED", "READY", "TERMINATED"} {
		c.execution = state
		per0018SettlePair(t, c, "CLOSE", perCompatDenied)
	}
}

// per0018SettlePair 每项收尾动作都须重验当前完整动作权限。
func per0018SettlePair(t *testing.T, c perCompatCase, action string, want perCompatResult) {
	t.Helper()
	per0018Expect(t, c.settle(action, true), want)
	per0018Expect(t, c.settle(action, false), perCompatDenied)
}

// per0018Hold 缺冻结依据、无人或多人承接及结果未核清时暂停收尾。
func per0018Hold(t *testing.T, c perCompatCase, action string) {
	t.Helper()
	c.frozen = false
	per0018SettlePair(t, c, action, perCompatHold)
	// 新任务池不得代替旧单的唯一承接人。
	c.frozen = true
	for _, count := range []int{0, 2} {
		c.handlers = count
		per0018SettlePair(t, c, action, perCompatHold)
	}
	// 结果未明仅能走原命令回查。
	c.handlers, c.unapplied = 1, false
	per0018SettlePair(t, c, action, perCompatHold)
}

// TestPER0018CommandDomains 服务绑定升级后仍只认原操作，两个域均须有同号受理。
func TestPER0018CommandDomains(t *testing.T) {
	for _, domain := range []string{"WF_PER_TERM_CREATE", "PER_TERM_CREATE", "WF_PER_TRANSFER_TAKE", "PER_TRANSFER_TAKE"} {
		op := per0018Prefix + "CreatePersonnelTransfer"
		r := per0018Receipt(op, domain)
		per0018Expect(t, r.lookup(op, r.saved, true), perCompatLookup)
		per0018Expect(t, r.lookup(per0018Prefix+"CreatePersonnelTerm", r.saved, true), perCompatDenied)
	}
}

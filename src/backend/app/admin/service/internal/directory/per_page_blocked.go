// 工作台处理入口和原单受阻说明，不能用页签资格代替单据授权。
package directory

import (
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"google.golang.org/protobuf/proto"
	"slices"
	"strings"
	"time"
)

// blockedMenu 只用当前选账已排除拒绝的完整门店来源，不依赖筛选结果。
func (x *workSession) blockedMenu() *bool {
	if x.me == nil || x.me.Person == "" {
		return nil
	}
	items := x.personnelCatalog()
	// 独立处置和受阻执行分别判断。
	for _, r := range x.me.Rows {
		if r.Kind != "STORE" || r.Group != "" || r.BookID != x.Actor.BookID || !x.Now.Before(r.Until) {
			continue
		}
		if blockedGrant(items[r.ItemID]) {
			return proto.Bool(true)
		}
	}
	return nil
}

// blockedGrant 核准目录中的办理节点必须覆盖至少一种受阻状态。
func blockedGrant(it scopecatalog.Item) bool {
	p, err := scopecatalog.NormalizeProfile(it.Profile)
	if err != nil || p.Flow != "confirm" {
		return false
	}
	for _, op := range []string{"recover", "exception_return", "terminate", "execute"} {
		if it.Action != op && !strings.HasSuffix(it.Action, "_"+op) {
			continue
		}
		return slices.Contains(p.States, "BLOCKED") || op == "recover" && slices.Contains(p.States, "PENDING") || op == "execute" && slices.Contains(p.States, "CHECKING")
	}
	return false
}

// blockedDocument 保留关联改动实际语义，替代生效后的新原单按原离职办理。
func (p *pageTicket) blockedDocument() string {
	if kind := p.t.deskDocument(); kind == "MERGE" || kind == "SPLIT" || kind == "END_SUPPORT" {
		return kind
	}
	if p.doc.Kind == "EXIT_REPLACE" {
		return "REPLACE_EXIT"
	}
	if link := p.t.body.ExitLink; link != nil {
		if link.Action == "RESTORE_EXIT" && (link.Revoke || link.Last < p.t.Now.Format(time.DateOnly)) {
			return "CORRECT_EXIT"
		}
		return link.Action
	}
	return p.doc.Kind
}

// blockedKind 只说明记录中已出现的阻碍，不能把依赖待核等同于永久失效。
func (p *pageTicket) blockedKind() (string, string) {
	i := p.item
	switch {
	case i.Execution == "CHECKING" || p.t.execution != nil && p.t.execution.TerminateCommandID != nil:
		return "RESULT_PENDING", "正在核对结果"
	case i.Issue == "PER_NUMBER_PENDING" || i.Issue == "PER_NUMBER_EXHAUSTED":
		return blockedIssue(i.Issue)
	case i.Execution == "":
		return "APPROVAL_EMPTY", "当前没有可处理的审批人"
	case p.facts.NameReview:
		return "NAME_RECHECK", "需要另一位有权人员重新核对同名"
	// 锁期按原业务分别提示。
	case i.Issue == "PER_PERIOD_LOCK" && p.doc.Kind == "ENTRY":
		return "ARRIVAL_LOCK", p.entryLockReason()
	case i.Issue == "PER_PERIOD_LOCK":
		return "MOVE_LOCK", "异动日期所在期间已锁定，请核实锁定依据"
	case i.Issue == "PER_IDENTITY_LOST" && p.doc.Kind == "EXIT":
		return "EXIT_OWNER_LOST", "原离职提交人失权，须核实当前有效安排"
	}
	return blockedIssue(i.Issue)
}

// blockedIssue 只使用受控原因码，不能直接返回外部处理方的文本。
func blockedIssue(issue string) (string, string) {
	switch issue {
	case "PER_NUMBER_EXHAUSTED":
		return "NUMBER_EXHAUSTED", "新工号已用尽，须核实可沿用的原号和发号结果"
	case "PER_NUMBER_PENDING", "PER_NUMBER_HELD":
		return "NUMBER_PENDING", "发号记录或剩余数量待核实"
	case "PER_IDENTITY_LOST", "PER_INITIATOR":
		return "IDENTITY_LOST", "原办理身份或资格失效，请核实能否恢复"
	case "PER_BASIS_INVALID", "PER_FROZEN":
		return "BASIS_INVALID", "原批准依据失效，须复查原件及当前安排"
	case "PER_SERVICE":
		return "EXECUTION_FAILED", "办理服务不可用，请核实原办理结果"
	}
	return "EXECUTION_FAILED", "办理受阻，请核查当前依据"
}

// blockedNext 区分审批中、已批准原单和未落实的关联改动。
func (p *pageTicket) blockedNext() string {
	i := p.item
	if numberWaiting(i) {
		return "请配置人员双人核实发号记录，核实前保留原申请，不能直接终止"
	}
	if i.GetBlockedKind() == "RESULT_PENDING" {
		return "只回查原结果，不能重办或终止"
	}
	// 关联改动逐项说明保留内容。
	switch i.GetDocumentKind() {
	case "ENTRY_DATE":
		return "原安排和原编制保留，实际到岗日期不同须按实重报"
	case "REPLACE_EXIT":
		return "仅结束本次替代，原离职安排继续有效"
	case "CORRECT_EXIT":
		return "仍按原日期离职，查清后另提更正"
	case "RESTORE_EXIT":
		return "保留原截止、工作和交接，仅退本次新增预留，按当前状态重新申请"
	case "RESCHEDULE_EXIT", "CANCEL_EXIT":
		return "回到原离职安排，保留原编制"
	}
	return p.originalNext()
}

// originalNext 原离职不得借通用终止撤销，异动和入职不释放已转实占用。
func (p *pageTicket) originalNext() string {
	if p.item.Execution == "" {
		if slices.Contains(p.item.Actions, "REASSIGN") {
			return "已同意的步骤不重来，保留编制，所有合格人均可办理"
		}
		if p.doc.Kind == "ENTRY" {
			return "终止审批后为审批退回，退还新增预留，改好后重新提交"
		}
		return "终止审批后回到待提交，只退本次新增预留"
	}
	// 原单执行终止后按实际保留的安排提示。
	switch p.doc.Kind {
	case "EXIT":
		return "保留原离职安排，按期限申请改期或取消，永久失权须核实后申请替代"
	case "ENTRY":
		return "终止后已取消，保留报到和未结事项，核实日期与工号后按原内容重新填写"
	case "MOVE":
		return "终止后保留原工作及占用，核实日期和工号后重新办理异动"
	}
	return "终止后保留原安排，须另单重审"
}

// blockedView 列表仅开放查阅，执行决定要在单据锁内另验当前依据。
func (p *pageTicket) blockedView() {
	i := p.item
	if !canResolveDesk(i) {
		return
	}
	if i.Execution != "" && !numberWaiting(i) {
		// 经办和本人只读我发起的，不进入独立处置页。
		i.Actions = slices.DeleteFunc(i.Actions, func(a string) bool { return a == "TERMINATE" || a == "RESTORE" || a == "CHECK" })
		if !p.t.owners.excluded(p.t.me.Person, p.t.aliases) && p.t.independentHandler(workActor(p.t.me)) {
			i.Actions = append(i.Actions, "VIEW_BLOCKED")
		}
	}
	if canResolveDesk(i) {
		p.duty, p.home, p.other = "approvalView", true, false
	}
}

// ownerBlocked 原提交人只读受阻原因，撤回仍按原待办判断。
func (p *pageTicket) ownerBlocked() bool {
	i, pool := p.item, p.t.pool
	return numberWaiting(i) || i.Execution == "BLOCKED" || i.Execution == "CHECKING" || i.State == "BLOCKED" || i.State == "PENDING" && pool != nil && pool.task != nil && !pool.live
}

// entryLockReason 计划日与实到日不同时，改期期间内任一日都可能命中锁。
func (p *pageTicket) entryLockReason() string {
	if p.differentArrivalDay {
		return "改期涉及的期间已锁定，请核实报到和查验依据"
	}
	return "实际到岗日所在期间已锁定，请核实报到和查验依据"
}

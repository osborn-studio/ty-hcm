// 接手只判定当前经办权及应失效的旧资格。调用方从同一原单和关联改期的锁内快照取值。
package perstore

import (
	"math"

	"go-wind-admin/app/admin/service/internal/flow"
)

// takeoverLease 绑定经办和填写资格，原单版本与两个代次都不能跨窗口沿用。
type takeoverLease struct {
	owner      flow.Actor // 当前经办的成员、绑定和原始自然人键。
	version    int64      // 原单当前办理版本，独立于冻结修订。
	ownerEpoch int64      // 本单经办代次，同时约束原件读取和下载。
	fillEpoch  int64      // 本步填写代次，换人时本人填写也须刷新。
}

// takeoverInput 只接受服务端核实的事实，页面不能声明授权、审批结束或参与身份。
type takeoverInput struct {
	current         takeoverLease     // 当前锁内经办资格。
	expected        takeoverLease     // 请求所依据的原经办资格与版本。
	kind            string            // 入职、异动或离职。
	stage           string            // 原单当前业务进度。
	approval        string            // 当前步骤的审批依据，退回与撤回分别按结束记录判定。
	releaseVerified bool              // 已核对本轮有权撤回、审批退回或重查仍无人后的独立终止记录。
	changeClear     bool              // 已核实关联改期不处于审批中、审批受阻或待查。
	outcomeKnown    bool              // 原单及关联指令的执行结果均已核清。
	confirmed       bool              // 已确认到岗，后续补查须另派，不再换经办。
	fillMode        string            // 原填写方式，不适用、员工本人或经办代录。
	cause           string            // 处置人核实的换人事由类别。
	authorized      bool              // 指派人当前有处置权，已核实事由与原因记录。
	qualified       bool              // 接手 HR 有本单范围、对应动作及必要资料权，代录另验。
	conflictScope   bool              // 发生跨范围查重时同时覆盖冲突对象。
	candidate       flow.Actor        // 接手人的当前有效绑定。
	principal       string            // 接手方委托人原键，无委托时为空。
	employee        string            // 本单员工或登记主体的稳定身份键。
	historyVerified bool              // 已从原单及改期历史还原实际参与人、委托人和历次身份。
	approvers       []string          // 原单及关联改期已批准者的实际人与委托人，包含历史键。
	reviewers       []string          // 同名核对实际人和委托人的历史键。
	aliases         map[string]string // 服务端核准的原键至当前根的直接映射，仅供回避比较。
}

// takeoverDelta 只追加本次接手事实。历史经办和新经办双方均须回避原单及改期审批。
// 原步骤、填写方式、已填内容、材料、补件单、原核验和历次参与记录不在更新范围内。
type takeoverDelta struct {
	revoke          takeoverLease // 撤销旧经办办理、待办、缓存和读件资格，旧链接及旧填写页失效。
	next            takeoverLease // 新经办资格，连同委托人追加参与记录，禁止覆盖原创建或提交人。
	principal       string        // 追加记录保留原委托键，不能写成当前根。
	duty            string        // 仅延续当前经办步骤或移交核实，不含审批、亲验、处置及执行。
	transferWriter  bool          // 仅可编辑的代录稿换绑填写人，本人填写权不移交。
	recheckNames    bool          // 接手方曾核同名，须整组换代重核并保留旧结论。
	recheckApproval bool          // 已批入职仅因换绑或范围失效换人时，执行前复查原批准资格。
}

// decideTakeover 只产出同一事务要应用的变更，拒绝时不返回任何部分指令。
func decideTakeover(q takeoverInput) (takeoverDelta, error) {
	// 指派和接手均须获权，身份不全或回避冲突时不披露进度。
	if !q.permitted() || !q.independent() {
		return takeoverDelta{}, flow.ErrForbidden
	}
	// 旧版本必须可推进，且与请求所据的经办、绑定及代次一致。
	if !q.current.canAdvance() {
		return takeoverDelta{}, flow.ErrInvalid
	}
	// 接手、审批和撤回竞争时只允许首个匹配版本的请求。
	if q.expected != q.current {
		return takeoverDelta{}, flow.ErrConflict
	}
	// 审批或执行尚未核清时，接手本身不能改变其状态。
	if !q.allowedStage() {
		return takeoverDelta{}, flow.ErrState
	}
	return q.delta(), nil
}

// canAdvance 同步检查三个计数，避免溢出或从无效版本恢复旧权。
func (l takeoverLease) canAdvance() bool {
	// 三项均为正整数且至少可以递增一次。
	for _, n := range [...]int64{l.version, l.ownerEpoch, l.fillEpoch} {
		// 任意一项不可推进都不能换人。
		if n <= 0 || n == math.MaxInt64 {
			return false
		}
	}
	return true
}

// permitted 仅接受经核实无法继续办理或存在不可见查重冲突的事由。
func (q takeoverInput) permitted() bool {
	// 指派和办理两种授权不能相互代替。
	if !q.authorized || !q.qualified {
		return false
	}
	// 原人仍可办理时，只能因查重冲突转给同时有权的另一位经办。
	switch q.cause {
	case "LEFT", "DISABLED", "REBOUND", "SCOPE_LOST":
		return true
	case "CROSS_SCOPE":
		return q.conflictScope
	}
	return false
}

// independent 复用人员键和单层根映射约束，按原单及关联改期的完整历史回避。
func (q takeoverInput) independent() bool {
	old, next := q.current.owner, q.candidate
	// 受托方及委托方都须可识别，禁止同一人借新账号或委托继续办理。
	if !q.historyVerified || !singleRoots(q.aliases) || !keys(q.employee) {
		return false
	}
	// 原经办绑定不得继承。
	if !takeoverActors(old, next) {
		return false
	}
	// 委托双方不能归为同一个自然人。
	if q.principal != "" && (!keys(q.principal) || q.root(q.principal) == q.root(next.PersonKey)) {
		return false
	}
	// 不允许无法还原的参与记录或遗漏的批准依据。
	return (q.approval != "APPROVED" || len(q.approvers) > 0) && keys(q.approvers...) && keys(q.reviewers...) &&
		!q.includesParty(old.PersonKey, q.employee) && !q.includesParty(q.approvers...)
}

// takeoverActors 先核实原人和接手人均有可追溯的成员、绑定和稳定键。
func takeoverActors(old, next flow.Actor) bool {
	// 同一绑定不能成为替换后的新经办身份。
	return old.MemberID > 0 && next.MemberID > 0 && old.BindingID > 0 && next.BindingID > 0 &&
		old.BindingID != next.BindingID && keys(old.PersonKey, next.PersonKey)
}

// root 仅将已核准的别名用于比较，不改写原始参与键。
func (q takeoverInput) root(key string) string {
	// 没有别名的原始身份即当前根。
	if root, ok := q.aliases[key]; ok {
		return root
	}
	return key
}

// includesParty 统一比较接手双方与被回避人或同名核对人。
func (q takeoverInput) includesParty(people ...string) bool {
	actor, principal := q.root(q.candidate.PersonKey), q.root(q.principal)
	// 对照已展开的原单与关联改期参与链。
	for _, person := range people {
		// 命中任一方都适用同一回避规则。
		if root := q.root(person); root == actor || root == principal {
			return true
		}
	}
	return false
}

// allowedStage 以最新进度与审批状态共同判断，不能用接手代替退回、撤回或终止审批。
func (q takeoverInput) allowedStage() bool {
	// 关联改期未清、未知结果或已确认到岗时不换经办。
	if !q.changeClear || !q.outcomeKnown || q.confirmed {
		return false
	}
	// 结束在审流程须有已核实的本轮依据，状态文字本身不足以放行。
	if (q.approval == "RETURNED" || q.approval == "WITHDRAWN") && !q.releaseVerified {
		return false
	}
	// 异动和离职只允许待提交，不能继承已批准的执行身份。
	switch q.kind {
	case draftFormKey:
		return q.entryStage()
	case "term", "secondment", "transfer", "exit":
		return q.stage == "SUBMIT" && q.fillMode == "NONE" &&
			(q.approval == draftState || q.approval == "RETURNED" || q.approval == "WITHDRAWN")
	}
	return false
}

// entryStage 区分未发起、填写中、退回后和已批未确认到岗。
func (q takeoverInput) entryStage() bool {
	// 未发起尚无填写人，已发起的填写方式必须明确。
	if q.stage == "START" {
		return q.approval == draftState && q.fillMode == "NONE"
	}
	// 不允许未知填写方式被当作代录。
	if q.fillMode != "SELF" && q.fillMode != "PROXY" {
		return false
	}
	// 撤回返回待核验，审批退回单列，改好后以新稿的最新进度为准。
	if q.approval == draftState {
		return q.stage == "FILL" || q.stage == "VERIFY" || q.stage == "SUPPLEMENT"
	}
	// 其余只接受审批结果与返回步骤相符的三种组合。
	return (q.approval == "WITHDRAWN" && q.stage == "VERIFY") ||
		(q.approval == "RETURNED" && q.stage == "RETURNED") ||
		(q.approval == "APPROVED" && q.stage == "ARRIVAL")
}

// delta 同步替换经办和填写代次，不转移任何已完成的查验或执行身份。
func (q takeoverInput) delta() takeoverDelta {
	old := q.current
	// 原资格由调用方在同一事务撤销，旧方不能重取原件或沿用历史链接。
	d := takeoverDelta{
		revoke: old, principal: q.principal, recheckNames: q.includesParty(q.reviewers...),
		next: takeoverLease{owner: q.candidate, version: old.version + 1, ownerEpoch: old.ownerEpoch + 1, fillEpoch: old.fillEpoch + 1},
	}
	// 已批待到岗仅交核实事项，即使实际日期被锁也不能移交亲验。
	if q.stage == "ARRIVAL" {
		d.duty = "VERIFY_ONLY"
		d.recheckApproval = q.cause == "REBOUND" || q.cause == "SCOPE_LOST"
		return d
	}
	// 其他允许阶段只延续原步骤，员工本人填写始终不随经办转移。
	d.duty, d.transferWriter = "CONTINUE", q.fillMode == "PROXY"
	return d
}

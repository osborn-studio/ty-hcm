// 固定审批的单修订状态转换。调用方必须在同一事务内按旧版本保存任务、事件和受理结果。
package flow

import (
	"math"
	"strings"
	"time"
)

const (
	// ErrIncomplete 表示送审的必填材料尚不完整。
	ErrIncomplete BizException = "FLOW_INCOMPLETE"
	// ErrState 表示动作不适用于当前业务状态。
	ErrState BizException = "FLOW_STATE"
)

// Basis 对应提交时不可变的表单、来源及审批依据。
type Basis struct {
	RuleID      int64     // 固定表单规则版本行。
	Steps       int32     // 冻结规则总步数。
	Digest      string    // 服务端基于来源、表单、关键字段、预览版本及人员生成的摘要。
	EffectiveAt time.Time // 约定生效时刻，按原始值冻结。
}

// Revision 是当前原单的业务修订。保留冻结版及当前待办代次。
type Revision struct {
	Number     int32  // 业务修订号，从一开始。
	Version    int64  // 行版本。
	State      string // 审批状态。
	Owner      Actor  // 原经办人。
	Submitter  Actor  // 原提交人。
	Frozen     Basis  // 提交依据，批准后不覆盖。
	Step       int32  // 待办节点序号。
	Generation int32  // 待办指派代次。
	Assignee   Actor  // 当前实际办理人。
	IssueCode  string // 预检失败或受阻原因。
	Reason     string // 经核准的退回理由。
}

// Decision 中的授权和身份由后端在事务内提供，界面不得直接填入。
type Decision struct {
	Action          string         // 要执行的操作。
	Actor           Actor          // 实际当前操作者。
	Authorized      bool           // 当前动作的完整权限，含操作范围和本人限制。
	Number          int32          // 目标修订号。
	ExpectedVersion int64          // 条件更新前的行版本。
	Generation      int32          // 旧任务代次。
	Complete        bool           // 服务端已验证条件必填、附件和有效来源。
	Preview         Basis          // 前次预览依据。
	Current         Basis          // 服务端确认时重新计算的依据。
	Route           Resolution     // 当前节点按冻结规则重新解析的候选人。
	Next            Resolution     // 待指派节点的实时候选人。
	Pool            *PersonnelPool // 仅有原单登记的新人事任务按池处理，旧指派与组织不传。
	Exceptional     bool           // 双方无法办理或有必须改版的依据。
	Terminated      bool           // 仓储核实执行指令已不可逆地终止。
	Reason          string         // 退回原因。
}

// Decide 不修改输入。返回版本须由仓储在相同原单及当前修订条件下原子更新。
func Decide(r Revision, c Decision) (Revision, error) {
	// 先验权限，阻断他人重放。
	if err := r.check(c); err != nil {
		return r, err
	}
	// 拒绝时返回原修订，成功迁移才推进版本。
	out, err := advance(r, c)
	// 校验失败时原版本保持不变。
	if err != nil {
		return r, err
	}
	// 后继修订单独从第一版开始。
	if out.Number == r.Number {
		out.Version++
	}
	return out, nil
}

// check 校验操作权限、版本及待办代次。
func (r Revision) check(c Decision) error {
	// 可信主体必须具有完整操作授权。
	if !c.Authorized || !c.Actor.valid() {
		return ErrForbidden
	}
	// 仅处理能推进的正整数版本。
	if r.Version <= 0 || r.Version == math.MaxInt64 || r.Number <= 0 {
		return ErrInvalid
	}
	// 旧修订、旧页面、旧任务均不能继续办理。
	if c.ExpectedVersion != r.Version || c.Number != r.Number || c.Generation != r.Generation {
		return ErrConflict
	}
	return nil
}

// advance 按当前前态分派。已完成的原单不能直接重开。
func advance(r Revision, c Decision) (Revision, error) {
	// 只有重送才建立新行。
	if c.Action == "REVISE" {
		return successor(r, c)
	}
	// 批准前撤回由原提交人办理，独立于审批人操作。
	if c.Action == "WITHDRAW" && (r.State == "PENDING" || r.State == "BLOCKED") {
		return withdraw(r, c.Actor)
	}
	// 人事多人竞争仍由同一修订版本、授权和受理流程推进。
	if c.Pool != nil && r.State != "DRAFT" {
		return c.Pool.decide(r, c)
	}
	// 只开放明确列出的状态。
	switch r.State {
	case "DRAFT":
		return edit(r, c)
	case "PENDING":
		return handle(r, c)
	case "BLOCKED":
		return repair(r, c)
	}
	return r, ErrState
}

// withdraw 按原提交身份核对撤回资格。
func withdraw(r Revision, a Actor) (Revision, error) {
	// 换绑不能沿用原撤回权。
	if a != r.Submitter {
		return r, ErrForbidden
	}
	return finished(r, "WITHDRAWN"), nil
}

// successor 返回待插入的新修订，写入时须同时推进原单当前修订号。
func successor(r Revision, c Decision) (Revision, error) {
	// 已批准修订须查证原指令已封止。已生效另走更正单。
	if r.State != "RETURNED" && r.State != "WITHDRAWN" && (r.State != "APPROVED" || !c.Terminated) {
		return r, ErrState
	}
	// 禁止修订号溢出。
	if r.Number == math.MaxInt32 {
		return r, ErrInvalid
	}
	return Revision{Number: r.Number + 1, Version: 1, State: "DRAFT", Owner: c.Actor}, nil
}

// edit 仅原经办人可以暂存、放弃或确认送审。
func edit(r Revision, c Decision) (Revision, error) {
	// 核验原始经办关联。
	if r.Owner != c.Actor {
		return r, ErrForbidden
	}
	// 旧受阻说明在重新编辑时清除。
	r.IssueCode = ""
	// 仅接受草稿操作。
	switch c.Action {
	case "SAVE":
		return r, nil
	case "VOID":
		return finished(r, "VOID"), nil
	case "SUBMIT":
		return submit(r, c)
	}
	return r, ErrState
}

// submit 同时检查审批版本及完整性。缺少指派时只登记草稿异常。
func submit(r Revision, c Decision) (Revision, error) {
	// 按正式提交的最新条件校验。
	if !c.Complete {
		return r, ErrIncomplete
	}
	// 预览与提交之间发生的规则或来源变化必须重新预览。
	// 旧预览不允许提交。
	if err := c.Current.checkPreview(c.Preview); err != nil {
		return r, err
	}
	// 多人任务提交前同时验证所有节点，首步不预选胜者。
	if c.Pool != nil {
		r.Submitter, r.Frozen = c.Actor, c.Current
		return c.Pool.submit(r)
	}
	// 首节点未解析成功时不得生成受理号、冻结记录或可办任务。
	person, err := resolveFor(c.Next, r.Owner, c.Actor)
	// 受阻草稿仍可继续编辑。
	if err != nil {
		r.IssueCode = err.Error()
		return r, nil
	}
	r.Submitter, r.Frozen = c.Actor, c.Current
	return assigned(r, 1, 1, person), nil
}

// checkPreview 强制预览依据完整且与提交时核实的值相同。
func (b Basis) checkPreview(preview Basis) error {
	// 不允许无版本、缺节点或空摘要的提交。
	if b.RuleID <= 0 || b.Steps <= 0 || !present(b.Digest, 64) {
		return ErrInvalid
	}
	// 发布新版本后必须重新预览。
	if b != preview {
		return ErrConflict
	}
	return nil
}

// resolveFor 用修订中的自然人覆盖候选输入中的比对依据，避免提交后换绑自审。
func resolveFor(route Resolution, owner, submitter Actor) (Actor, error) {
	route.OwnerKey, route.SubmitterKey = owner.PersonKey, submitter.PersonKey
	return Resolve(route)
}

// assigned 生成一个当前有效节点。重派时仓储须关闭旧代次。
func assigned(r Revision, step, generation int32, person Actor) Revision {
	r.Step, r.Generation = step, generation
	r.State, r.Assignee, r.IssueCode = "PENDING", person, ""
	return r
}

// finished 关闭活动任务，原经办人和冻结依据保留。
func finished(r Revision, state string) Revision {
	r.State, r.Assignee, r.IssueCode = state, Actor{}, ""
	r.Step, r.Generation = 0, 0
	return r
}

// returned 普通退回和异常退回均要求非空理由。
func returned(r Revision, reason string) (Revision, error) {
	reason = strings.TrimSpace(reason)
	// 退回理由按业务字符数限制。
	if !present(reason, 500) {
		return r, ErrInvalid
	}
	r.Reason = reason
	return finished(r, "RETURNED"), nil
}

// handle 仅实际指派的独立人员可作决定，系统可另行暂停失效任务。
func handle(r Revision, c Decision) (Revision, error) {
	// 节点必须归属已冻结规则。
	if r.Step < 1 || r.Step > r.Frozen.Steps || r.Generation < 1 {
		return r, ErrState
	}
	// 当前节点每次操作均重新校验实际办理人。
	actor, err := resolveFor(c.Route, r.Owner, r.Submitter)
	// 暂停请求允许记录无法指派的原因。
	if c.Action == "SUSPEND" {
		return suspend(r, actor, err)
	}
	// 正常办理没有合法候选时必须拒绝。
	if err != nil {
		return r, err
	}
	return decideStep(r, c, actor)
}

// decideStep 校验代办身份并关闭或推进当前任务。
func decideStep(r Revision, c Decision, actor Actor) (Revision, error) {
	// 仍获权的其他人不能抢办。
	if actor != r.Assignee || actor != c.Actor {
		return r, ErrForbidden
	}
	// 退回必须有明确原因。
	if c.Action == "RETURN" {
		return returned(r, c.Reason)
	}
	// 仅批准动作可以推进节点。
	if c.Action != "APPROVE" {
		return r, ErrState
	}
	// 终审后由调用方在同一事务建立唯一执行指令。
	if r.Step == r.Frozen.Steps {
		return finished(r, "APPROVED"), nil
	}
	return nextStep(r, c.Next), nil
}

// suspend 当前任务失效后转为受阻，不能将新候选直接当作原指派。
func suspend(r Revision, current Actor, cause error) (Revision, error) {
	// 当前指派仍有效时不得强制暂停。
	if cause == nil && current == r.Assignee {
		return r, ErrState
	}
	r.State, r.Assignee, r.IssueCode = "BLOCKED", Actor{}, "FLOW_ASSIGNEE_CHANGED"
	// 保留可处置的业务原因。
	if cause != nil {
		r.IssueCode = cause.Error()
	}
	return r, nil
}

// nextStep 中间节点批准与后续受阻可以同时成立。
func nextStep(r Revision, route Resolution) Revision {
	actor, err := resolveFor(route, r.Owner, r.Submitter)
	// 下一节点当前无人可办，记录当前节点决定并落一条受阻任务。
	if err != nil {
		r.State, r.Assignee, r.IssueCode = "BLOCKED", Actor{}, err.Error()
		r.Step++
		r.Generation = 1
		return r
	}
	return assigned(r, r.Step+1, 1, actor)
}

// repair 仅允许修复原规则下的指派或另权异常退回。
func repair(r Revision, c Decision) (Revision, error) {
	// 已核实不能继续办理且另有处置权限。
	if c.Action == "EXCEPTION_RETURN" {
		return exceptionalReturn(r, c)
	}
	// 保留原规则并递增代次。
	if c.Action != "REASSIGN" {
		return r, ErrState
	}
	return reassign(r, c.Next)
}

// reassign 保留受阻节点顺序并重新解析。
func reassign(r Revision, next Resolution) (Revision, error) {
	// 检查代次和所处节点。
	if r.Generation <= 0 || r.Generation == math.MaxInt32 || r.Step <= 0 || r.Step > r.Frozen.Steps {
		return r, ErrState
	}
	actor, err := resolveFor(next, r.Owner, r.Submitter)
	// 缺少合法人选时保留受阻状态。
	if err != nil {
		return r, err
	}
	return assigned(r, r.Step, r.Generation+1, actor), nil
}

// exceptionalReturn 无法继续原冻结流程时才可退回。
func exceptionalReturn(r Revision, c Decision) (Revision, error) {
	// 独立于普通节点退回权验证特殊处置条件。
	if !c.Exceptional {
		return r, ErrForbidden
	}
	return returned(r, c.Reason)
}

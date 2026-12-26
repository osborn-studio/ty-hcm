// 人事池与单人指派共用 Decide 的修订、版本、授权和关闭规则。
package flow

import "math"

// PersonnelPool 由事务内查得的候选和历史组成，原始来源由服务端定位。
type PersonnelPool struct {
	approvalPool                  // 当前代的实时复核结果和下一步首代候选。
	Step         int32            // 读取任务时的步骤。
	SourceKey    string           // 实际办理人指定的一条来源。
	recheck      []approvalSource // 按冻结规则另行核实的下一代全部候选，与旧池分离。
}

// submit 只在所有步骤都有人能处理时建立首代任务。
func (p PersonnelPool) submit(r Revision) (Revision, error) {
	p.revision = r
	// 不允许缺少任一步的人选。
	if _, err := p.checkSubmission(); err != nil {
		return r, err
	}
	return assigned(r, 1, 1, Actor{}), nil
}

// decide 基于已锁定修订重新检查接收记录、实际人和委托身份。
func (p PersonnelPool) decide(r Revision, c Decision) (Revision, error) {
	p.revision = r
	// 重新找人和无人处置均不借用普通审批资格。
	if c.Action == "SUSPEND" || c.Action == "REASSIGN" || c.Action == "EXCEPTION_RETURN" {
		return p.recover(c)
	}
	// 不能用同事或另一来源的资格办理。
	if err := p.checkDecision(c, p.Step, p.SourceKey); err != nil {
		return r, err
	}
	// 退回无需核看，但必须填写原因。
	if c.Action == "RETURN" {
		return returned(r, c.Reason)
	}
	// 只有终审才能登记执行。
	if r.Step == r.Frozen.Steps {
		return finished(r, "APPROVED"), nil
	}
	return p.next(r)
}

// next 接收生效后只复核下一步，失去全部资格则保留接收结果并暂停。
func (p PersonnelPool) next(r Revision) (Revision, error) {
	blocked, err := p.exclusions()
	// 不把未知的回避身份解释为无人。
	if err != nil {
		return r, err
	}
	next := assigned(r, r.Step+1, 1, Actor{})
	_, err = p.available(p.steps[r.Step], 1, blocked)
	// 金额、人员或授权依据损坏须回滚，确实无人方能暂停。
	if err == ErrNoApprover {
		return suspend(next, Actor{}, err)
	}
	return next, err
}

// recover 先核原池，再核原规则，分清可办、需要换代和确实无人。
func (p PersonnelPool) recover(c Decision) (Revision, error) {
	r := p.revision
	blocked, err := p.exclusions()
	// 必须还原全部已知当事人和当前任务。
	if err != nil {
		return r, err
	}
	if err = p.checkStep(c, p.Step); err != nil {
		return r, err
	}
	// 经办、委托人和员工自己不得作独立处置。
	if blocked[c.Actor.PersonKey] || !p.resolution(p.steps[r.Step-1]).independent(c.Actor) {
		return r, ErrForbidden
	}
	// 关闭、超过代次或仍有任一合格人的原办件不能被接管。
	if r.State != "PENDING" && r.State != "BLOCKED" || r.Generation == math.MaxInt32 {
		return r, ErrState
	}
	return p.rechoose(c, blocked)
}

// rechoose 没人能看原件也按无人重查。输入或规则不可信时整笔拒绝。
func (p PersonnelPool) rechoose(c Decision, blocked map[string]bool) (Revision, error) {
	r := p.revision
	step := p.steps[r.Step-1]
	_, err := p.available(step, r.Generation, blocked)
	// 不能挤掉原有候选。
	if err == nil {
		return r, ErrState
	}
	if !unavailable(err) {
		return r, err
	}
	// 只在本代全部失效后按原规则验证下一代。
	step.sources = p.recheck
	_, err = p.available(step, r.Generation+1, blocked)
	if err != nil {
		return p.noCandidate(c, err)
	}
	return p.redispatch(c)
}

// unavailable 区分可处置的缺员与输入、授权来源错误。
func unavailable(err error) bool {
	return err == ErrNoApprover || err == ErrForbidden
}

// redispatch 重查有人时只能按理由换代，不能终止或重新接收。
func (p PersonnelPool) redispatch(c Decision) (Revision, error) {
	r := p.revision
	// 不能以暂停或终止请求自动代办重派。
	if c.Action != "REASSIGN" {
		return r, ErrState
	}
	// 重新派发必须单独说明原因。
	if !present(c.Reason, 500) {
		return r, ErrInvalid
	}
	return assigned(r, r.Step, r.Generation+1, Actor{}), nil
}

// noCandidate 审批受阻和终止是两笔不同的授权办理，均不得产生执行。
func (p PersonnelPool) noCandidate(c Decision, cause error) (Revision, error) {
	r := p.revision
	// 仅将缺人和缺原件权限归为可处置的受阻。
	if !unavailable(cause) {
		return r, cause
	}
	if r.State == "PENDING" && c.Action == "SUSPEND" {
		return suspend(r, Actor{}, ErrNoApprover)
	}
	// 受阻后须在退回事务再次核实无人。
	if r.State == "BLOCKED" && c.Action == "EXCEPTION_RETURN" {
		return exceptionalReturn(r, c)
	}
	return r, ErrState
}

// 人事池与单人指派共用 Decide 的修订、版本、授权和关闭规则。
package flow

// PersonnelPool 由事务内查得的候选和历史组成，原始来源由服务端定位。
type PersonnelPool struct {
	approvalPool        // 当前代的实时复核结果和下一步首代候选。
	Step         int32  // 读取任务时的步骤。
	SourceKey    string // 实际办理人指定的一条来源。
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

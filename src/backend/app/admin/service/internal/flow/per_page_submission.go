// 列表和审批对当前办理人的所有步骤复用同一候选校验。
package flow

// CanSubmit 以送审后的提交人复核候选，不建立任务、不保存预览。
func (p PersonnelPool) CanSubmit(r Revision, actor Actor) bool {
	r.Submitter = actor
	r.Frozen.Steps = int32(len(p.steps))
	p.revision = r
	_, err := p.checkSubmission()
	return err == nil
}

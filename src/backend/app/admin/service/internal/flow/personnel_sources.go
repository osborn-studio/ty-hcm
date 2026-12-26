// 目录只提供可信原单、冻结节点和实时核准来源，不将整个池暴露给接口。
package flow

// NewPersonnelPool 从本笔业务核实的门店和表单确定顺序，入职单须核看原件。
func NewPersonnelPool(base Resolution, employee string, nodes []Node, kind string) *PersonnelPool {
	p := approvalPool{base: base, employee: employee, kind: singleApproval}
	// 只认经核准的表单业务分类。
	if kind == "ENTRY" {
		p.kind = entryApproval
	}
	// 首代和重派都不能改变已冻结的节点顺序。
	for _, node := range nodes {
		p.steps = append(p.steps, approvalStep{nodeCode: node.Code, receiving: node.Action == "receive"})
	}
	return &PersonnelPool{approvalPool: p}
}

// PoolSource 标记一条独立审批授权，绝不把同人的其他来源拼接进来。
type PoolSource struct {
	Candidate  Candidate // 核实绑定和权限后的实际人、应办人。
	Key        string    // 直接或委托授权证明。
	Generation int32     // 目标任务代次。
}

// Include 仅把能独立处理当前节点的来源同时加入落库集合与流程判定。
func (p *PersonnelPool) Include(step int32, s PoolSource) bool {
	// 所有身份均已由目录和绑定查得。
	if step < 1 || int(step) > len(p.steps) || s.Generation < 1 || !present(s.Key, 128) {
		return false
	}
	node := &p.steps[step-1]
	base := p.base
	base.NodeCode = node.nodeCode
	// 初次分派也逐条拒绝无效委托、本人和经办人。
	if !s.Candidate.eligible(base) || s.Candidate.Assignee.PersonKey == p.employee || s.Candidate.Principal.PersonKey == p.employee {
		return false
	}
	node.sources = append(node.sources, approvalSource{candidate: s.Candidate, key: s.Key, generation: s.Generation})
	return true
}

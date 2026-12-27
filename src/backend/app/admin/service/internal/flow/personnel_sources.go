// 目录只提供可信原单、冻结节点和实时核准来源，不将整个池暴露给接口。
package flow

// NewPersonnelPool 从本笔业务核实的门店和表单确定顺序，入职单须核看原件。
func (base Resolution) NewPersonnelPool(employee string, nodes []Node, kind string, crossStore bool) *PersonnelPool {
	p := approvalPool{base: base, employee: employee, kind: singleApproval}
	// 只有实际接收店与原店不同才启用两步，其他同店事项保持一步。
	if crossStore {
		switch kind {
		case "TRANSFER":
			p.kind = storeTransfer
		case "PART_TIME":
			p.kind = otherStorePost
		case "SECONDMENT":
			p.kind = temporarySupport
		}
	}
	if kind == "ENTRY" {
		p.kind = entryApproval
	}
	// 首代和重派都不能改变已冻结的节点顺序。
	for _, node := range nodes {
		p.steps = append(p.steps, approvalStep{nodeCode: node.Code, receiving: node.Action == "receive"})
	}
	return &PersonnelPool{approvalPool: p}
}

// ReceiptStore 使用本单冻结目标店验证接收委托，不改变终审的原店范围。
func (p *PersonnelPool) ReceiptStore(object string) {
	if len(p.steps) == 2 && p.steps[0].receiving {
		p.steps[0].store = object
	}
}

// PoolSource 标记一条独立审批授权，绝不把同人的其他来源拼接进来。
type PoolSource struct {
	ViewSet    string    // 当前来源有资格核看的完整原件范围。
	Candidate  Candidate // 核实绑定和权限后的实际人、应办人。
	Key        string    // 直接或委托授权证明。
	Generation int32     // 目标任务代次。
	Recheck    bool      // 当前步按冻结规则重查的新代来源，不能直接办理。
}

// Include 仅把能独立处理当前节点的来源同时加入落库集合与流程判定。
func (p *PersonnelPool) Include(step int32, s PoolSource) bool {
	// 所有身份均已由目录和绑定查得。
	if step < 1 || int(step) > len(p.steps) || s.Generation < 1 || !present(s.Key, 128) {
		return false
	}
	node := &p.steps[step-1]
	base := p.base
	base.NodeCode, base.ScopeKey = node.nodeCode, p.resolution(*node).ScopeKey
	// 初次分派也逐条拒绝无效委托、本人和经办人。
	if !s.Candidate.eligible(base) || s.Candidate.Assignee.PersonKey == p.employee || s.Candidate.Principal.PersonKey == p.employee {
		return false
	}
	row := approvalSource{candidate: s.Candidate, key: s.Key, generation: s.Generation, viewSet: s.ViewSet}
	if s.Recheck {
		p.recheck = append(p.recheck, row)
	} else {
		node.sources = append(node.sources, row)
	}
	return true
}

// Current 以真实接收记录和当前修订定位动作，工作台与写入使用同一资格门槛。
func (p *PersonnelPool) Current(r Revision, received bool) (Resolution, error) {
	p.revision, p.received, p.Step = r, received, r.Step
	if !p.ordered() || r.Step < 1 || int(r.Step) > len(p.steps) {
		return Resolution{}, ErrState
	}
	q := p.resolution(p.steps[r.Step-1])
	return q, p.checkStep(Decision{Route: q}, r.Step)
}

// Availability 先验未关闭的原池，只有全部失效才判断是否可按原规则重派。
func (p PersonnelPool) Availability() (live, fresh bool, err error) {
	blocked, err := p.exclusions()
	if err != nil || p.Step < 1 || int(p.Step) > len(p.steps) {
		return false, false, ErrInvalid
	}
	node := p.steps[p.Step-1]
	_, err = p.available(node, p.revision.Generation, blocked)
	if err == nil || !unavailable(err) {
		return err == nil, false, err
	}
	// 无人能看入职原件亦走此处。
	node.sources = p.recheck
	_, err = p.available(node, p.revision.Generation+1, blocked)
	if unavailable(err) {
		return false, false, nil
	}
	return false, err == nil, err
}

// ConfirmViewed 只在原件端复核成功后标记本人本步的同一份授权，不复制到重派来源。
func (p *PersonnelPool) ConfirmViewed(actor Actor, set string) {
	if p.Step < 1 || int(p.Step) > len(p.steps) || set == "" {
		return
	}
	step := &p.steps[p.Step-1]
	for i, s := range step.sources {
		if s.key == p.SourceKey && s.candidate.Assignee == actor && s.generation == p.revision.Generation && s.viewSet == set {
			step.sources[i].viewed = approvalView{actor: actor, sourceKey: s.key, number: p.revision.Number, generation: s.generation, setDigest: set}
			return
		}
	}
}

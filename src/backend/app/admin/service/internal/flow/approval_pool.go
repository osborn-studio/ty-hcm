// 人事审批只判定冻结步骤与当前候选资格。组织单人指派仍由 Resolve、Decide 处理。
package flow

// approvalKind 由服务端按已核实的事项和门店关系归类，不作为接口或存储编码。
type approvalKind uint8

const (
	singleApproval   approvalKind = iota + 1 // 其余已批准的一步事项。
	entryApproval                            // 入职或重新入职，须核看证件。
	storeTransfer                            // 换店。
	otherStorePost                           // 增加别店兼岗。
	temporarySupport                         // 临时支援。
)

// approvalParty 保存经办、接手或提出时的实际人及委托方，不含单纯接收人。
type approvalParty struct {
	actorKey     string // 历史参与人的自然人键。
	principalKey string // 当时被代理人，无代理时为空。
}

// approvalView 仅汇总同一任务池行上全部必看件均已授准、完整返回并确认核看的证据。
type approvalView struct {
	actor      Actor  // 实际核看人及绑定。
	sourceKey  string // 授权或委托版本来源。
	number     int32  // 本单修订号。
	generation int32  // 本步任务代次。
	setDigest  string // 覆盖双方绑定及资格版、资料范围和有序必看件版本的摘要。
}

// approvalSource 是一条来源的独立复核结果，撤权不得借用同人的其他来源。
type approvalSource struct {
	candidate  Candidate    // 按原规则重新核权的双方及委托。
	key        string       // 直接授权证明或委托行号加版本。
	generation int32        // 此来源所属代次。
	viewSet    string       // 本来源当前获权查看的完整必看集合摘要，无权或缺件时为空。
	viewed     approvalView // 当前来源已完成的核看证明。
}

// approvalStep 保留冻结节点的业务含义，不用角色或显示名推断接收。
type approvalStep struct {
	store     string           // 接收确认使用已冻结目标店，其他节点沿用原范围。
	nodeCode  string           // 冻结节点编码。
	receiving bool             // 是否接收店确认。
	sources   []approvalSource // 送审时为原规则候选，办理时仅取该任务未关闭的池行。
}

// approvalPool 的身份、范围和核看依据均取服务端同一快照，不接受前端传入。
type approvalPool struct {
	revision Revision        // 拟冻结或已冻结的修订及当前任务进度。
	base     Resolution      // 企业、账套、业务、对象和核权时刻，节点与候选由各步提供。
	kind     approvalKind    // 核准的人事事项类别。
	employee string          // 员工本人稳定键。
	history  []approvalParty // 原单及关联改期的回避链，含双方原键、已核别名和当前根。
	steps    []approvalStep  // 按冻结顺序排列的所有步骤。
	received bool            // 本修订第一步已有接收店确认记录。
}

// ordered 严格限定接收在前、审批在后，单步事项不得附加接收或分级审批。
func (p approvalPool) ordered() bool {
	// 实际路线须和冻结总步数相同。
	if int(p.revision.Frozen.Steps) != len(p.steps) {
		return false
	}
	// 只有三类跨店事项需要接收，同一节点不能重复使用。
	switch p.kind {
	case singleApproval, entryApproval:
		return len(p.steps) == 1 && !p.steps[0].receiving
	case storeTransfer, otherStorePost, temporarySupport:
		return len(p.steps) == 2 && p.steps[0].receiving && !p.steps[1].receiving &&
			p.steps[0].nodeCode != p.steps[1].nodeCode
	}
	return false
}

// resolution 以修订当事人覆盖外部身份，复用原有节点、委托与自然人校验。
func (p approvalPool) resolution(step approvalStep) Resolution {
	r := p.base
	if step.receiving && step.store != "" {
		r.ScopeKey = step.store
	}
	r.NodeCode, r.Candidates = step.nodeCode, nil
	r.OwnerKey, r.SubmitterKey = p.revision.Owner.PersonKey, p.revision.Submitter.PersonKey
	return r
}

// exclusions 在筛选前一次核对人事边界和历史双方，身份不明拒绝整单。
func (p approvalPool) exclusions() (map[string]bool, error) {
	// 不接收组织业务、缺失身份和未知步骤。
	if p.base.BusinessCode != "PER" || !p.ordered() || !present(p.employee, 64) ||
		!p.revision.Owner.valid() || !p.revision.Submitter.valid() {
		return nil, ErrInvalid
	}
	// 员工本人始终回避。
	blocked := map[string]bool{p.employee: true}
	// 曾经办或提出的一方都不能作为本次的委托人或代理人。
	for _, pair := range p.history {
		// 空的可选委托方与非法委托键分开处理。
		if !present(pair.actorKey, 64) || pair.principalKey != "" && !present(pair.principalKey, 64) {
			return nil, ErrInvalid
		}
		// 空委托键不会命中已校验的自然人身份。
		blocked[pair.actorKey], blocked[pair.principalKey] = true, true
	}
	return blocked, nil
}

// approvalKey 保留同一实办人的多个授权来源，按绑定和指定来源定位。
type approvalKey struct {
	actor  Actor  // 实办人当前身份。
	source string // 本次选用的来源。
}

// approvalCandidates 逐来源保留仍可竞争的候选。
type approvalCandidates map[approvalKey]approvalSource

// add 拒绝空来源和重复行，避免按输入顺序任选一份授权。
func (live approvalCandidates) add(s approvalSource) error {
	// 授权来源必须能单独定位。
	if !present(s.key, 128) {
		return ErrInvalid
	}
	id := approvalKey{actor: s.candidate.Assignee, source: s.key}
	// 同人同来源不允许存在两份依据。
	if _, exists := live[id]; exists {
		return ErrAmbiguous
	}
	live[id] = s
	return nil
}

// candidates 按任务代次和当前完整授权筛选，不合并同人的不同来源。
func (step approvalStep) candidates(r Resolution, generation int32, blocked map[string]bool) (approvalCandidates, error) {
	live := make(approvalCandidates)
	// 节点和范围不完整时不能当作无人。
	if !r.valid() {
		return nil, ErrInvalid
	}
	// 只接受本代中仍有资格且双方均无需回避的来源。
	for _, s := range step.sources {
		c := s.candidate
		// 原有资格校验包含委托双方绑定、有效期、范围、权限和经办回避。
		if s.generation != generation || !c.eligible(r) || blocked[c.Assignee.PersonKey] || blocked[c.Principal.PersonKey] {
			continue
		}
		// 按实办身份和来源分别保留。
		if err := live.add(s); err != nil {
			return nil, err
		}
	}
	return live, nil
}

// available 送审和实际竞争共用同一资格门槛，入职至少需要一人有权核看全套原件。
func (p approvalPool) available(step approvalStep, generation int32, blocked map[string]bool) (approvalCandidates, error) {
	live, err := step.candidates(p.resolution(step), generation, blocked)
	// 区分无有效来源与有候选但缺资料权限。
	if err != nil {
		return nil, err
	}
	// 全部失权时由调用方按原规则重查，不在此处增派。
	if len(live) == 0 {
		return nil, ErrNoApprover
	}
	// 送审只验可看，不提前要求查看记录。
	for _, s := range live {
		// 其余一步或跨店事项无需入职核看。
		if p.kind != entryApproval || present(s.viewSet, 64) {
			return live, nil
		}
	}
	return nil, ErrForbidden
}

// checkSubmission 逐步校验首代候选，返回无法送审的步骤号。
func (p approvalPool) checkSubmission() (int32, error) {
	blocked, err := p.exclusions()
	// 整体配置错误不归于单个步骤。
	if err != nil {
		return 0, err
	}
	// 接收和审批分别验权，允许同一人两次合法入池。
	for i, step := range p.steps {
		// 下一步无人也不能提交。
		if _, err := p.available(step, 1, blocked); err != nil {
			return int32(i + 1), err
		}
	}
	return 0, nil
}

// checkStep 核对普通办理和无人处置共同的范围、节点和接收记录。
func (p approvalPool) checkStep(c Decision, step int32) error {
	r, q := p.revision, c.Route
	// 使用当前登录范围复核原单，切账后的旧页不能继续。
	if q.TenantID != p.base.TenantID || q.BookID != p.base.BookID || q.BusinessCode != p.base.BusinessCode {
		return ErrForbidden
	}
	// 单人任务、关闭任务、无效代次或无接收依据的第二步不得竞争。
	if r.Assignee != (Actor{}) || r.Generation < 1 || r.Step < 1 ||
		r.Step > r.Frozen.Steps || int(r.Step) > len(p.steps) || p.received != (r.Step == 2) {
		return ErrState
	}
	if q.ScopeKey != p.resolution(p.steps[r.Step-1]).ScopeKey {
		return ErrForbidden
	}
	// 不能以另一节点的动作越步。
	if step != r.Step || q.NodeCode != p.steps[r.Step-1].nodeCode {
		return ErrConflict
	}
	return nil
}

// checkDecision 仅验证本次竞争资格，胜者仍须由仓储按步骤、代次和版本原子确定。
func (p approvalPool) checkDecision(c Decision, step int32, key string) error {
	// 复用单修订权限、版本和代次检查。
	if err := p.revision.check(c); err != nil {
		return err
	}
	blocked, err := p.exclusions()
	// 无法核实回避链时不得抢办。
	if err != nil {
		return err
	}
	// 不允许缺失授权来源。
	if !present(key, 128) {
		return ErrInvalid
	}
	// 只复核当前步，已完成的接收不因事后人员变化失效。
	if p.revision.State != "PENDING" || c.Action != "APPROVE" && c.Action != "RETURN" {
		return ErrState
	}
	// 限于同账套同对象的当前步骤。
	if err := p.checkStep(c, step); err != nil {
		return err
	}
	return p.checkSource(c, key, blocked)
}

// checkSource 决定仅接受当前实办身份指定的一份有效来源。
func (p approvalPool) checkSource(c Decision, key string, blocked map[string]bool) error {
	live, err := p.available(p.steps[p.revision.Step-1], c.Generation, blocked)
	// 无有效候选时不得办理。
	if err != nil {
		return err
	}
	s, found := live[approvalKey{actor: c.Actor, source: key}]
	// 不允许借其他人的资格或同人的另一份来源。
	if !found {
		return ErrForbidden
	}
	// 核看限制不扩展到退回和其他事项。
	if p.kind == entryApproval && c.Action == "APPROVE" {
		return s.checkView(c)
	}
	return nil
}

// checkView 入职同意须由该来源的实际办理人核看本修订本代的原件。
func (s approvalSource) checkView(c Decision) error {
	// 失去原件权限后旧核看失效。
	if !present(s.viewSet, 64) {
		return ErrForbidden
	}
	want := approvalView{actor: c.Actor, sourceKey: s.key, number: c.Number, generation: c.Generation, setDigest: s.viewSet}
	// 缺件、错人、换代或资料版本不同须重新看全。
	if s.viewed != want {
		return ErrIncomplete
	}
	return nil
}

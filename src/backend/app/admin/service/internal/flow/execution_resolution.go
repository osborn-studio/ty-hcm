// 人事执行仅判定锁内快照的下一状态，指令封代、留证和占用结算由调用方同事务处理。
package flow

// personnelExecutionBasis 将本次签署绑定到同一修订、有效指令和处置身份。
type personnelExecutionBasis struct {
	RevisionID   int64  // 原批准修订号。
	ExecutionID  int64  // 唯一执行记录号。
	Generation   int64  // 当前未封指令代次。
	BlockID      int64  // 本代当前受阻证据号，解除后清零。
	Business     string // 从冻结事项归类的业务，关联改动与原离职分开。
	RootBusiness string // 仅关联改动取冻结原单的业务分类，与本次签署一并复核。
	State        string // 签署所依据的执行前态。
	InputDigest  string // 指令保留的原批准摘要。
	BasisDigest  string // 含改期、亲验及代次的有效依据摘要。
	Actor        Actor  // 实际办理人及当前绑定。
	PrincipalKey string // 委托人的自然人键，直接办理时为空。
}

// personnelExecutionReview 只接受服务端重查的事实，不接收客户端自报的结论。
type personnelExecutionReview struct {
	Current                 personnelExecutionBasis // 锁内重读的当前依据。
	Signed                  personnelExecutionBasis // 请求或回查绑定的原依据。
	Approval                Revision                // 对应修订的审批状态与冻结资料。
	Request                 Command                 // 本动作的版本、完整授权、原因和证明。
	Result                  Receipt                 // 原尝试的权威查证结果，未发起时为空。
	Unapplied               bool                    // 核清未办、无重复或其他在途办理，零尝试还须证实未发起。
	ClosedThrough           int32                   // 连续核实不可再投的最后尝试号。
	NewBlockID              int64                   // 本次新登记的受阻证据号。
	Obstacle                string                  // 重新核实的具体受阻类别。
	Basis                   string                  // 本次核实阻碍的依据摘要，新受阻证据按此留档。
	PriorBasis              string                  // 当前受阻证据登记时的依据摘要，未受阻为空。
	Verified                bool                    // 已核实阻碍适用范围、现行依据及无待核更正。
	EmployeeKey             string                  // 本单员工自然人键。
	Excluded                []string                // 已核全的回避人员，含历次经办、提出、查验及被认定失权者。
	Proposer                Actor                   // 异动取消提出人的原绑定。
	ProposerPrincipal       string                  // 提出方的委托人自然人键。
	ProposerAuthorized      bool                    // 提出方身份、代理及全范围取消权仍然有效。
	NoShowVerified          bool                    // 已确认未到，无争议、在途改动或已证实的号尽。
	ExitCancellationApplied bool                    // 同一原离职的取消已重审且实际生效。
	ReplacementApproved     bool                    // 同一安排的合法替代已最终获批，须同步封存原单。
}

// resolvePersonnelExecution 区分原指令回查、受阻登记及合法关闭，不产生投递或释放动作。
func resolvePersonnelExecution(e Execution, p personnelExecutionReview) (Execution, error) {
	// 所有结果先核原批准、执行版本和当次签署。
	if err := p.validate(e); err != nil {
		return e, err
	}
	// 待核仅允许按原号回查，先成功时保留事实。
	if p.Request.Action == "CHECK" {
		return p.reconcile(e)
	}
	// 未查清全部尝试时不能登记阻碍或关闭。
	if !p.unapplied(e) {
		return e, ErrState
	}
	// 未投递先留受阻；已受阻依据变化也只追加重记。
	if p.Request.Action == "BLOCK" && (e.State == "READY" || e.State == "BLOCKED") {
		return p.block(e)
	}
	return p.close(e)
}

// validate 复用公共核权，已有封止意图时仅准查证原指令。
func (p personnelExecutionReview) validate(e Execution) error {
	// 公共检查仍负责动作授权、时钟、指令和期望版本。
	err := e.check(p.Request)
	// 旧封止在途时允许核对迟到的成功回执。
	if err != nil && (err != ErrState || e.TerminateCommandID <= 0 || p.Request.Action != "CHECK") {
		return err
	}
	// 不能将审批受阻、其他处理方或缺失依据当作人事执行。
	k := p.Current
	if p.Approval.State != "APPROVED" || !k.validFor(e.Identity.HandlerCode) {
		return ErrInvalid
	}
	// 解锁再锁即便原因相同也会更换证据号，不沿用旧签署。
	if k != p.Signed || k.State != e.State || k.InputDigest != e.Identity.InputDigest || k.InputDigest != p.Approval.Frozen.Digest {
		return ErrConflict
	}
	return nil
}

// validFor 冻结业务须属于原处理方，禁止借通用组织指令办理。
func (k personnelExecutionBasis) validFor(handler string) bool {
	// 关联键和有效摘要缺一不可。
	if k.RevisionID <= 0 || k.ExecutionID <= 0 || k.Generation <= 0 || !validDigest(k.BasisDigest) {
		return false
	}
	// 关联改动只能走冻结原单的处理方，其他业务不接受附带的根分类。
	business := k.Business
	if business == "AMEND" {
		business = k.RootBusiness
	} else if k.RootBusiness != "" {
		return false
	}
	switch business {
	case "ENTRY":
		return handler == "PER_ENTRY"
	case "MOVE", "TRANSFER", "EXIT", "RESOLUTION":
		return handler == "PER_TERM"
	}
	return false
}

// reconcile 公共回查保留成功重放和未知不变的规则，禁止以普通回执绕过独立关闭。
func (p personnelExecutionReview) reconcile(e Execution) (Execution, error) {
	// 已生效或结果未知均由原指令和尝试号校验。
	switch p.Result.Outcome {
	case "APPLIED", "UNKNOWN":
		// 沿用公共回执校验，未知不推进版本。
		return ApplyReceipt(e, p.Result)
	case "NOT_APPLIED":
		// 仅证明本次未生效还须核清之前所有尝试及真实阻碍。
		if e.State != "CHECKING" || !p.unapplied(e) {
			return e, ErrState
		}
		return p.block(e)
	}
	return e, ErrInvalid
}

// unapplied 查清所有旧尝试和其他生效途径，不从缺少回执推断未生效。
func (p personnelExecutionReview) unapplied(e Execution) bool {
	// 已有事实、重复记录、在途或封止缺口均不能关单。
	if !p.Unapplied || p.ClosedThrough != e.AttemptNo || e.ReceiptKey != "" || e.ResultRef != "" {
		return false
	}
	// 从未发起时不能混入其他指令的回执。
	r := p.Result
	if e.AttemptNo == 0 {
		return r == (Receipt{})
	}
	// 最后一次查证须关联原指令，不能复用迟到、矛盾或没有封止证明的结果。
	return r.Identity == e.Identity && r.AttemptNo == e.AttemptNo && r.Outcome == "NOT_APPLIED" &&
		r.Sealed && present(r.EvidenceRef, 64) && r.ReceiptKey == "" && r.ResultRef == "" &&
		(e.State == "CHECKING" || r.EvidenceRef == e.EvidenceRef)
}

// block 独立登记真实阻碍，未到日、核号等待均不构成受阻证据。
func (p personnelExecutionReview) block(e Execution) (Execution, error) {
	// 新阻碍必须有独立证据，不能覆盖上一条阻碍。
	if p.NewBlockID <= 0 || !p.validObstacle() {
		return e, ErrInvalid
	}
	// 已受阻仅在本次动作明确重记新证据时推进版本。
	if e.State == "BLOCKED" {
		return p.reblock(e)
	}
	if p.Current.BlockID != 0 {
		return e, ErrInvalid
	}
	// 待核沿用公共封止检查，仅细化已查实的阻碍类别。
	if e.State == "CHECKING" {
		next, err := ApplyReceipt(e, p.Result)
		// 公共规则拒绝时保留原执行。
		if err != nil {
			return e, err
		}
		next.IssueCode = p.Obstacle
		return next, nil
	}
	return p.blockReady(e)
}

// reblock 保留旧证据及尝试，只把当前阻碍推进到本次核实版本。
func (p personnelExecutionReview) reblock(e Execution) (Execution, error) {
	// 仅依据确已变化的阻碍可以重记，完全相同只是重复登记。
	if p.Request.Action != "BLOCK" || p.Current.BlockID <= 0 || p.NewBlockID <= 0 || e.IssueCode == "" || !p.changedObstacle() {
		return e, ErrState
	}
	// 未投递的执行以最新受阻证明作为关闭前核据。
	if e.AttemptNo == 0 {
		if !present(p.Request.EvidenceRef, 64) {
			return e, ErrState
		}
		e.EvidenceRef = p.Request.EvidenceRef
	}
	e.IssueCode = p.Obstacle
	return e.progress(e, nil)
}

// changedObstacle 新登记必须绑定与当前受阻证据不同的核实依据。
func (p personnelExecutionReview) changedObstacle() bool {
	return validDigest(p.Basis) && validDigest(p.PriorBasis) && p.Basis != p.PriorBasis
}

// blockReady 未到生效日也可查实受阻，不制造一次虚假投递。
func (p personnelExecutionReview) blockReady(e Execution) (Execution, error) {
	// 已进入其他流程或缺少凭据不能登记。
	if e.State != "READY" || e.IssueCode != "" || !present(p.Request.EvidenceRef, 64) {
		return e, ErrState
	}
	// 既有尝试保留原封止凭据，新阻碍另由证据号定位。
	if e.AttemptNo == 0 {
		e.EvidenceRef = p.Request.EvidenceRef
	}
	e.State, e.IssueCode = "BLOCKED", p.Obstacle
	return e.progress(e, nil)
}

// validObstacle 按业务核实锁定、号尽、批准依据失效或可恢复的实际依赖缺失。
func (p personnelExecutionReview) validObstacle() bool {
	// 事由仍待核或已解除时不得借旧证据处置。
	if !p.Verified {
		return false
	}
	// 具体核准记录、日期交集与不可恢复性由所属业务逐项复验。
	b := p.Current.Business
	switch p.Obstacle {
	case "PER_PERIOD_LOCK":
		// 原离职和关联改动只可登记受阻，不以锁期作为这两类单的通用终止理由。
		if b == "EXIT" || b == "AMEND" {
			return p.Request.Action == "BLOCK" || p.Request.Action == "CHECK"
		}
		return b == "ENTRY" || b == "MOVE" || b == "TRANSFER" || b == "RESOLUTION"
	case "PER_NUMBER_EXHAUSTED":
		// 只核准需要新号的入职或调入。
		return b == "ENTRY" || b == "TRANSFER"
	case "PER_BASIS_INVALID", "PER_IDENTITY_LOST", "PER_DEPENDENCY":
		// 依赖缺失可记录受阻，能否终止另验。
		return true
	}
	return false
}

// close 仅返回新终态，不在核查期间占用终止命令号。
func (p personnelExecutionReview) close(e Execution) (Execution, error) {
	// 原终态、在途或证据不完整时不能产生关闭结果。
	if !p.closable(e) {
		return e, ErrState
	}
	// 实际人和代理均须有当前动作授权并回避本人。
	k, c := p.Current, p.Request
	if !present(p.EmployeeKey, 64) || !k.Actor.valid() || !p.allowed(e) {
		return e, ErrForbidden
	}
	// 原因及凭据随本次命令归档，不能以空说明关单。
	if c.CommandID <= 0 || !present(c.Reason, 500) || !present(c.EvidenceRef, 64) {
		return e, ErrInvalid
	}
	e.State, e.IssueCode, e.TerminateCommandID, e.EvidenceRef = "TERMINATED", "", c.CommandID, c.EvidenceRef
	return e.progress(e, nil)
}

// closable 状态与现行阻碍须一致，不允许一次跳过受阻登记。
func (p personnelExecutionReview) closable(e Execution) bool {
	// 实际签署人和其代表的委托人都不能是员工本人。
	k := p.Current
	if p.NewBlockID != 0 || k.Actor.PersonKey == p.EmployeeKey || k.PrincipalKey == p.EmployeeKey {
		return false
	}
	// 非空的委托人键必须能被可靠识别。
	if k.PrincipalKey != "" && !present(k.PrincipalKey, 64) {
		return false
	}
	// 已完成、核验中及通用取消意图均不可再次关闭。
	switch e.State {
	case "READY":
		return k.BlockID == 0 && e.IssueCode == ""
	case "BLOCKED":
		// 受阻记录必须能定位当前证明。
		return k.BlockID > 0 && present(e.IssueCode, 64) && present(e.EvidenceRef, 64)
	}
	return false
}

// allowed 正常关闭按冻结业务放行，原离职不接受通用异常终止。
func (p personnelExecutionReview) allowed(e Execution) bool {
	// 按动作逐项核实冻结业务。
	switch b := p.Current.Business; p.Request.Action {
	case "CANCEL_EXIT", "REPLACE":
		return b == "EXIT" && p.exitDecision()
	case "NO_SHOW":
		// 仅未受阻的入职或异动可以按各自规则正常取消。
		return b == "ENTRY" && e.State == "READY" && p.NoShowVerified
	case "CANCEL":
		// 异动按提出和复核二人分别验权。
		return (b == "MOVE" || b == "TRANSFER") && e.State == "READY" && p.dualCancellation()
	case "TERMINATE":
		// 通用终止必须已有受阻记录。
		return b != "EXIT" && e.State == "BLOCKED" && p.independentTermination(e)
	}
	return false
}

// exitDecision 取消和替代按原有核准结果互斥，两者都不能借用通用终止资格。
func (p personnelExecutionReview) exitDecision() bool {
	if p.Request.Action == "CANCEL_EXIT" {
		return p.ExitCancellationApplied && !p.ReplacementApproved
	}
	// 替代要求原提交人永久失权且同一安排无已生效取消。
	return p.Request.Action == "REPLACE" && p.Request.Permanent && p.ReplacementApproved && !p.ExitCancellationApplied
}

// dualCancellation 取消提出人与确认人各自复权，双方的委托链不得相交。
func (p personnelExecutionReview) dualCancellation() bool {
	// 同一成员、同一绑定、员工本人或同人换号均不合格。
	a, b := p.Proposer, p.Current.Actor
	scope := Resolution{OwnerKey: p.EmployeeKey, SubmitterKey: b.PersonKey}
	if !p.ProposerAuthorized || !scope.independent(a) || a.MemberID == b.MemberID || a.BindingID == b.BindingID {
		return false
	}
	// 两方实际人及委托人逐一回避。
	first, second := p.ProposerPrincipal, p.Current.PrincipalKey
	if first != "" && (!present(first, 64) || first == p.EmployeeKey || first == b.PersonKey || first == second) {
		return false
	}
	return a.PersonKey != second
}

// independentTermination 独立人不得自行认定失权，也不得替换签署时的事由。
func (p personnelExecutionReview) independentTermination(e Execution) bool {
	// 临时失权本身不能终止，另有经核准的永久阻碍时按该事由判定。
	if !p.Request.Permanent || p.Obstacle != e.IssueCode || p.Obstacle == "PER_DEPENDENCY" || !p.validObstacle() {
		return false
	}
	// 必须取得完整回避名单，按自然人而非账号比对。
	k := p.Current
	if !p.independentSigner(e.InitiatorKey) {
		return false
	}
	// 同一人可能曾担任多个角色，逐项检查全部身份。
	for _, person := range p.Excluded {
		// 缺失身份时不能推定独立。
		if !present(person, 64) || person == k.Actor.PersonKey || person == k.PrincipalKey {
			return false
		}
	}
	return true
}

// independentSigner 直接检查原执行及修订上的人员，不能因回避清单漏项而放行。
func (p personnelExecutionReview) independentSigner(initiator string) bool {
	// 历次经办至少包含原办理人，空集合不能证明已完成核查。
	if len(p.Excluded) == 0 {
		return false
	}
	// 自己办理和委托他人办理均须按原自然人回避。
	k := p.Current
	for _, key := range []string{initiator, p.Approval.Owner.PersonKey, p.Approval.Submitter.PersonKey} {
		// 历史修订中未设置的附加角色仍由完整回避清单覆盖。
		if key != "" && (key == k.Actor.PersonKey || key == k.PrincipalKey) {
			return false
		}
	}
	return true
}

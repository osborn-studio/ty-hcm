// 直接异动按原单重验工作、主岗、状态和资料版本，审批与真正执行共用。
package directory

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// registeredMove 直接填报与使用核准目标的原单均须在批准时重验。
func (t *approvalTicket) registeredMove() bool {
	return t.directMove() || t.registeredTransfer() || t.registeredGrade() || t.registeredEnd() || t.body.AssignmentDept != ""
}

// registeredEnd 已登记的提前结束没有接收目标，但仍属正式异动。
func (t *approvalTicket) registeredEnd() bool {
	return t.owners != nil && t.owners.docket.Kind == "MOVE" && t.body.Term != nil && endAssignment(t.body.Term.Axis)
}

// registeredGrade 只处理已登记的职级变更。
func (t *approvalTicket) registeredGrade() bool {
	return t.owners != nil && t.owners.docket.Kind == "MOVE" && t.body.Term != nil && t.body.Term.Axis == "GRADE"
}

// directMove 仅由服务端新建的本地异动使用直接填报路径。
func (t *approvalTicket) directMove() bool {
	return t.body.Term != nil && t.body.Term.Service == "PER_MOVE"
}

// readMove 原工作必须与授权门店、有效主账及预期版相符。
func (t *approvalTicket) readMove(q perstore.Lookup) (*termChange, error) {
	v := &termChange{approvalTicket: t, q: q, proof: *t.body.Term}
	if v.proof.Target != nil || !t.salaryMove() && !v.validDirectAxis() {
		return nil, ErrConflict
	}
	if err := v.reviewOriginal(); err != nil {
		return nil, err
	}
	if v.job.Version != q.Version || v.job.ExitRef != nil || v.job.OriginBookID != q.Book {
		return nil, ErrConflict
	}
	// 冻结全部原始事实，审批后任何前段变动均不得沿用批准。
	if err := v.freezeMove(); err != nil {
		return nil, err
	}
	if t.row != nil {
		return v, v.checkMoveDocket()
	}
	return v, nil
}

// moveSubject 原工作与当前自然人必须唯一匹配，不能给自己办理。
func (v *termChange) moveSubject() error {
	p, err := v.Tx.HcmPerPerson.Get(v.ctx, v.job.PersonID)
	if err != nil {
		return termLookupError(err)
	}
	if p.TenantID != v.q.Tenant || p.CanonicalID != nil || p.PersonKey == "" {
		return ErrConflict
	}
	// 首次受理尚无原单，须主动加载同人归并记录。
	if v.row == nil {
		v.aliases, err = v.approvalAliases()
		if err != nil {
			return err
		}
	}
	v.subject = p.PersonKey
	if v.partyRoot(v.body.Owner) == v.subject {
		return ErrForbidden
	}
	return nil
}

// checkMoveDocket 不允许从未登记旧单或其他人员、工作接续本次批准。
func (v *termChange) checkMoveDocket() error {
	if v.owners == nil || !v.matchesDocket(v.owners.docket) {
		return ErrConflict
	}
	d := v.owners.docket
	if d.SubjectKey != v.subject || valueOf(d.EmploymentID) != v.job.ID || valueOf(d.PersonID) != v.job.PersonID || !v.matchesMoveBasis(d) {
		return ErrConflict
	}
	if !v.ownerAllowed() || workActor(v.team.Members[v.Value.Owner.MemberID]) != v.Value.Owner {
		return roles.ErrForbidden
	}
	if v.row.ApprovalState == "APPROVED" {
		return v.moveVersions()
	}
	return v.movePeriod()
}

// movePeriod 送审与终审均按整个改写期间查锁，执行交给共同的受阻流程。
func (v *termChange) movePeriod() error {
	d := v.owners.docket
	companies, err := v.docketCompanies(d)
	if err != nil {
		return err
	}
	// 按原单业务匹配公司锁，不能用普通异动的锁期替代调动锁期。
	business := "MOVE"
	if v.registeredTransfer() {
		business = "TRANSFER"
	}
	w := perstore.ExecutionPeriods{Business: business, Companies: companies, From: v.q.Day, Aliases: v.aliases}
	return v.checkMovePeriod(w)
}

// checkMovePeriod 兼岗和支援按原单的有限期间查锁。
func (v *termChange) checkMovePeriod(w perstore.ExecutionPeriods) error {
	if additionalAssignment(v.proof.Axis) || v.relationMove() {
		if err := moveDates(&w, &v.proof); err != nil {
			return err
		}
	}
	d := v.owners.docket
	r := perstore.ExecutionRecord{Docket: d, At: v.Now, Row: &ent.HcmExecution{HandlerCode: v.handlerCode()}}
	if err := r.Periods(v.ctx, v.Tx, &w); err != nil {
		return err
	}
	if len(w.Locks) != 0 {
		return ErrConflict
	}
	return nil
}

// recheckMove 只认送审时的版本、内容和原单，不由审批人换填。
func (t *approvalTicket) recheckMove() error {
	v, err := t.loadTerm()
	if err != nil {
		return err
	}
	return v.moveVersions()
}

// moveVersions 资料版和冻结摘要在批准与执行时都要匹配。
func (v *termChange) moveVersions() error {
	var snap struct {
		DraftVersion int64          // 冻结前的工作流版本
		Docket       docketSnapshot // 送审时的资料版本
	}
	if json.Unmarshal(v.row.Snapshot, &snap) != nil || snap.DraftVersion <= 0 {
		return ErrConflict
	}
	// 对照送审时的生效版本，不能静默换用新配置。
	now, err := v.docketVersions(v.owners.docket)
	if err != nil {
		return err
	}
	if !snap.Docket.sameMoveVersions(now) {
		return ErrConflict
	}
	digest, err := v.frozenTerm(snap.DraftVersion)
	if err != nil || digest != v.Value.Frozen.Digest {
		return ErrConflict
	}
	return nil
}

// sameMoveVersions 两侧的公司、单店和原修订均不可更换。接收方沿用公司版时门店版本也必须相符。
func (s docketSnapshot) sameMoveVersions(now *docketSnapshot) bool {
	return now != nil && s.ID == now.ID && s.Root == now.Root && s.Parent == now.Parent && s.Basis == now.Basis && s.Source == now.Source &&
		s.Company == now.Company && s.Store == now.Store && s.OtherCompany == now.OtherCompany && s.OtherStore == now.OtherStore
}

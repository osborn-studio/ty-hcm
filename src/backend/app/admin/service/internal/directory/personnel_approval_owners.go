// 一次装配同根当前经办与历史经办，工作台、预览、决定均不逐单查库。
package directory

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// caseOwners 旧协议无办理记录时仍沿用原绑定。
type caseOwners struct {
	docket   *ent.HcmPerDocket    // 本单当前办理权。
	people   map[string]bool      // 整条原单的历任经办、本人及被代理人。
	assigned map[int64]flow.Actor // 对本单历次指派身份的校验。
}

// forRevision 原单未送稿按现经办，已批后转办不替换原提交人。
func (o *caseOwners) forRevision(r *ent.HcmRevision) flow.Actor {
	key := o.docket.OwnerBindingID
	if r.SubmitterBindingID != nil {
		key = *r.SubmitterBindingID
	}
	return o.assigned[key]
}

// currentOwner 已批后仍用当前办理权展示核实事项，不沿用原人读权。
func (t *approvalTicket) currentOwner() bool {
	actor := workActor(t.me)
	if t.owners == nil {
		return actor == t.Value.Owner
	}
	handler, ok := t.currentHandler()
	return ok && actor == handler
}

// excluded 别名与历史原键同时核查。
func (o *caseOwners) excluded(key string, aliases map[string]string) bool {
	if root := aliases[key]; root != "" {
		key = root
	}
	for k := range o.people {
		if k == key || aliases[k] == key {
			return true
		}
	}
	return false
}

// caseOwners 首先按工作台已加载的本账原单取根，再收齐同根事实。
func (x *workSession) caseOwners(cases map[int64]*ent.HcmCase) (map[int64]*caseOwners, error) {
	return x.loadCaseOwners(cases, true)
}

// loadCaseOwners 核对组的本人单独冻结，只有回避表需要将本人一并放入经办集合。
func (x *workSession) loadCaseOwners(cases map[int64]*ent.HcmCase, includeSubject bool) (map[int64]*caseOwners, error) {
	ids := slices.Collect(maps.Keys(cases))
	rows, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(x.Actor.TenantID)), d.BookID(x.Actor.BookID), d.CaseIDIn(ids...)).All(x.ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// 同一个原单的历次办理共用自然人回避集合。
	owners := map[int64]*caseOwners{}
	roots := map[int64]map[string]bool{}
	for _, row := range rows {
		if roots[row.RootCaseID] == nil {
			roots[row.RootCaseID] = map[string]bool{}
		}
		if includeSubject {
			roots[row.RootCaseID][row.SubjectKey] = true
		}
		owners[row.CaseID] = &caseOwners{row, roots[row.RootCaseID], map[int64]flow.Actor{}}
	}
	// 同时复原办理参与者和各版发起人，转交不能删除旧经办身份。
	if err = x.registerOwners(owners, roots); err != nil {
		return nil, err
	}
	return owners, x.registerCreators(owners, roots)
}

// registerOwners 参与者与指派人职责分开，不把指派人误作经办。
func (x *workSession) registerOwners(owners map[int64]*caseOwners, roots map[int64]map[string]bool) error {
	ids := slices.Collect(maps.Keys(roots))
	rows, err := x.Tx.HcmPerInvolvement.Query().Where(i.TenantID(int64(x.Actor.TenantID)), i.BookID(x.Actor.BookID), i.RootCaseIDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		registerOwner(owners[row.CaseID], roots[row.RootCaseID], row)
	}
	return nil
}

// registerOwner 参与身份按当时绑定记录，后续更名不改变回避链。
func registerOwner(o *caseOwners, seen map[string]bool, row *ent.HcmPerInvolvement) {
	switch row.RoleCode {
	case "APPROVE", "APPROVER", "APPROVED", "RECEIVE", "REVIEW", "CHECK_NAME", "INSPECT", "INSPECTOR", "RETURN", "EXCEPTION_RETURN", "WITHDRAW", "SUSPEND", "REASSIGN":
		return
	}
	seen[row.RolePersonKey] = true
	if row.RolePrincipalKey != nil {
		seen[*row.RolePrincipalKey] = true
	}
	if o != nil && row.RoleCode == "TAKEOVER" && row.OwnerEpoch <= o.docket.OwnerEpoch {
		o.assigned[row.RoleBindingID] = flow.Actor{BindingID: row.RoleBindingID, MemberID: uint32(row.RoleMemberID), PersonKey: row.RolePersonKey}
	}
}

// registerCreators 旧修订的创建和提交绑定不能因后续改期或换号从回避链消失。
func (x *workSession) registerCreators(owners map[int64]*caseOwners, roots map[int64]map[string]bool) error {
	ids := slices.Collect(maps.Keys(roots))
	rows, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(int64(x.Actor.TenantID)), d.BookID(x.Actor.BookID), d.RootCaseIDIn(ids...)).
		Select(d.FieldCaseID, d.FieldRootCaseID).All(x.ctx)
	if err != nil {
		return err
	}
	// 同根历史修订只查回避所需的绑定。
	byCase, cases := map[int64]int64{}, make([]int64, 0, len(rows))
	for _, row := range rows {
		cases = append(cases, row.CaseID)
		byCase[row.CaseID] = row.RootCaseID
	}
	revs, err := x.Tx.HcmRevision.Query().Where(r.TenantID(int64(x.Actor.TenantID)), r.BookID(x.Actor.BookID), r.CaseIDIn(cases...)).
		Select(r.FieldCaseID, r.FieldOwnerBindingID, r.FieldOwnerMemberID, r.FieldSubmitterBindingID).All(x.ctx)
	if err != nil {
		return err
	}
	return x.applyCreators(owners, roots, byCase, revs)
}

// applyCreators 人不在当前团队时仍按旧绑定还原身份。
func (x *workSession) applyCreators(owners map[int64]*caseOwners, roots map[int64]map[string]bool, byCase map[int64]int64, revs []*ent.HcmRevision) error {
	keys, err := x.creatorBindings(revs)
	if err != nil {
		return err
	}
	// 经办和提交身份均须能还原到真实自然人。
	for _, v := range revs {
		people := roots[byCase[v.CaseID]]
		people[keys[v.OwnerBindingID]] = true
		if v.SubmitterBindingID != nil {
			people[keys[*v.SubmitterBindingID]] = true
		}
		if people[""] {
			return ErrConflict
		}
		// 只有本次查询的原单需要返回办理人的成员与绑定。
		if o := owners[v.CaseID]; o != nil {
			o.assigned[v.OwnerBindingID] = flow.Actor{BindingID: v.OwnerBindingID, MemberID: uint32(v.OwnerMemberID), PersonKey: keys[v.OwnerBindingID]}
		}
	}
	return nil
}

// creatorBindings 一次按主键回查所有历史绑定。
func (x *workSession) creatorBindings(revs []*ent.HcmRevision) (map[int64]string, error) {
	var ids []int64
	for _, v := range revs {
		ids = append(ids, v.OwnerBindingID)
		if v.SubmitterBindingID != nil {
			ids = append(ids, *v.SubmitterBindingID)
		}
	}
	rows, err := x.Tx.HcmPersonBinding.Query().Where(b.IDIn(ids...)).All(x.ctx)
	keys := map[int64]string{}
	for _, v := range rows {
		keys[v.ID] = v.PersonKey
	}
	return keys, err
}

// submitDocket 接手只延续原步骤，补交中、填写中或未核同名不得送审。
func (t *approvalTicket) submitDocket() error {
	if t.owners == nil {
		return nil
	}
	row := t.owners.docket
	if !t.currentOwner() {
		return ErrForbidden
	}
	// 入职须完成核对，其他表单换人后回到提交节点。
	if t.row.FormKey == "entry" {
		if row.Stage != "VERIFY" && row.Stage != "RETURNED" {
			return ErrConflict
		}
	} else if row.OwnerEpoch > 1 && row.Stage != "SUBMIT" {
		return ErrConflict
	}
	return t.submitNames()
}

// submitNames 按单据来源决定何时核对同名结论。
func (t *approvalTicket) submitNames() error {
	row := t.owners.docket
	// 改期预览已在原单锁内复核同名结论，子单没有第二套发单查重来源。
	if row.Kind == "ENTRY_DATE" {
		return nil
	}
	// 姓名更正在本稿提交事务派发，批准前逐人核清，不能把旧稿结论作为新稿送审条件。
	if row.Kind == "IDENTITY" && t.body.Profile != nil && t.body.Profile.Field == "NAME" {
		return nil
	}
	return t.namesReady()
}

// namesReady 核对当前代次每个候选，缺结论或结论未决均停止。
func (t *approvalTicket) namesReady() error {
	row := t.owners.docket
	op := perstore.Takeover{Docket: row, Aliases: t.aliases, At: t.Now, InProgress: data.FirstDockets}
	if err := op.ReadNames(t.ctx, t.Tx); err != nil {
		return err
	}
	// 首稿送审再按最新全集比对冻结摘要，新增同名或资料变化一律退回。
	if err := t.compareEntryNames(&op); err != nil {
		return err
	}
	// 首稿与换版接手都需复验候选全集，包括先前已核实无人。
	if err := t.checkHandlerScope(&op); err != nil {
		return err
	}
	if t.nameRefresh != nil {
		return nil
	}
	return t.requireNameDecisions(op.Names)
}

// requireNameDecisions 补人后允许原经办或接手人重试，审批本身仍停在原步骤。
func (t *approvalTicket) requireNameDecisions(rows []*ent.HcmPerReview) error {
	if t.row.FormKey == "entry" && len(rows) > 0 && rows[0].State == "BLOCKED" {
		if t.Value.State != "DRAFT" {
			return ErrNameReviewersMissing
		}
		t.nameRetry = true
		return nil
	}
	// 已批到岗出现新的同名待核时，先返回可办步骤，不透露候选身份。
	if t.row.FormKey == "entry" && t.Value.State == "APPROVED" {
		for _, r := range rows {
			if r.State == "PENDING" {
				return ErrNameRecheck
			}
		}
	}
	return t.passedNames(rows)
}

// passedNames 核对每行异人结论及当事人与历任经办的回避关系。
func (t *approvalTicket) passedNames(rows []*ent.HcmPerReview) error {
	for _, r := range rows {
		if !nameReviewPassed(r) || r.ProofID == nil || r.SourceKey == nil || r.CheckActorKey == nil || t.owners.excluded(*r.CheckActorKey, t.aliases) {
			return ErrConflict
		}
		if r.CheckPrincipalKey != nil && t.owners.excluded(*r.CheckPrincipalKey, t.aliases) {
			return ErrConflict
		}
	}
	return nil
}

// nameReviewPassed 现行异人结论与历史已完成记录都可续办，其他状态一律停止。
func nameReviewPassed(r *ent.HcmPerReview) bool {
	if r == nil {
		return false
	}
	return r.State == "PASSED" && valueOf(r.Verdict) == "DIFFERENT" || r.State == "COMPLETED" && valueOf(r.Verdict) == "DISTINCT"
}

// compareEntryNames 送审只读比对，不用最新全集覆盖已冻结证据。
func (t *approvalTicket) compareEntryNames(op *perstore.Takeover) error {
	if t.row.FormKey != "entry" {
		return nil
	}
	// 先算最新全集，缺少查重依赖时禁止送审。
	m, ok, err := t.entryMatch(op)
	if err != nil || !ok {
		// 未能还原本单的核验资料，历史结论即使带着引用号也不能独立放行。
		if err == nil && len(op.Names) > 0 {
			return ErrConflict
		}
		return err
	}
	frozen, err := op.FrozenNames(t.ctx, t.Tx)
	if err != nil {
		return err
	}
	h := perstore.FirstMatch{Outcome: m.State, People: m.People, Source: frozen.Source, Version: frozen.Version}
	if m.State == "CANDIDATES" || len(op.Names) > 0 {
		return t.compareNameGroup(op, h, frozen)
	}
	return op.ConfirmNames(t.ctx, t.Tx, h, frozen)
}

// entryMatch 按最新密封资料重建当前代同组结论，不读明文也不写证据。
func (t *approvalTicket) entryMatch(op *perstore.Takeover) (data.EntryNameMatch, bool, error) {
	store := t.nameStore()
	m, ok, err := store.EntryNameMatchFor(t.ctx, t.Tx, op.Docket)
	if errors.Is(err, data.ErrPERDependency) {
		return data.EntryNameMatch{}, false, err
	}
	if err != nil || m.State == "CONFLICT" {
		return data.EntryNameMatch{}, true, ErrConflict
	}
	return m, ok, nil
}

// checkHandlerScope 审批人和查验人的权限不能替代本代接手人。
func (t *approvalTicket) checkHandlerScope(op *perstore.Takeover) error {
	if t.row.FormKey != "entry" || op.Docket.OwnerEpoch <= 1 {
		return nil
	}
	handler, ok := t.currentHandler()
	if ok {
		if _, err := t.nameScope(op, handler); err == nil {
			return nil
		}
	}
	return t.arrivalHandlerScope(op)
}

// arrivalHandlerScope 仅已批准的停用或离职接手人无须再次接手，最新候选变化仍须补核。
func (t *approvalTicket) arrivalHandlerScope(op *perstore.Takeover) error {
	if t.Value.State != "APPROVED" {
		return ErrForbidden
	}
	cause, err := t.arrivalHandlerCause()
	if err != nil {
		return err
	}
	if cause != "DISABLED" && cause != "LEFT" {
		return ErrForbidden
	}
	// 最新直接候选必须与原同名组完全一致。
	rows, err := t.latestNames(op)
	if err != nil {
		return err
	}
	if !sameNameGroup(rows, op.Names) {
		return ErrConflict
	}
	return nil
}

// arrivalHandlerCause 只按当前绑定识别已经确认的停用或离职事由。
func (t *approvalTicket) arrivalHandlerCause() (string, error) {
	b, err := t.Tx.HcmPersonBinding.Get(t.ctx, t.Value.Owner.BindingID)
	if err != nil {
		return "", err
	}
	return t.handlerCause(t.Value.Owner, b)
}

// sameNameGroup 只接受最新直接候选与既有核对组逐项一致。
func sameNameGroup(rows []*ent.HcmPerPerson, reviews []*ent.HcmPerReview) bool {
	if len(rows) != len(reviews) {
		return false
	}
	ids := map[int64]bool{}
	// 直接候选中的空行、非法编号和重复编号均不允许。
	for _, row := range rows {
		if row == nil || row.ID <= 0 || ids[row.ID] {
			return false
		}
		ids[row.ID] = true
	}
	// 既有核对组必须恰好覆盖上述候选集合。
	for _, row := range reviews {
		if row == nil || row.CandidateID == nil || !ids[*row.CandidateID] {
			return false
		}
		delete(ids, *row.CandidateID)
	}
	return len(ids) == 0
}

// currentHandler 按当前办理代和历史绑定还原经办。已批准后的交接不影响 t.Value.Owner。
func (t *approvalTicket) currentHandler() (flow.Actor, bool) {
	if t.owners == nil {
		return t.Value.Owner, true
	}
	row := t.owners.docket
	v, ok := t.owners.assigned[row.OwnerBindingID]
	return v, ok && row.RevisionID == t.row.ID && row.OwnerMember == int64(v.MemberID) && row.OwnerBindingID == v.BindingID && v.PersonKey != ""
}

// recordDocket 旧意见和池资格落账后才切办理记录，在新修订内记录实际经办。
func (t *approvalTicket) recordDocket(c *ent.HcmCommand) error {
	if t.owners == nil {
		return nil
	}
	if err := t.advanceDocket(); err != nil {
		return err
	}
	if err := t.keepEntryForm(c); err != nil {
		return err
	}
	// 离职替代按独立经办记录，入职原件的留存不改变其他原单的经办归属。
	if c.ActionCode != "PER_SUBMIT" && c.ActionCode != "PER_EXIT_REPLACE" && t.Value.State != "DRAFT" {
		return nil
	}
	// 经办回避链入库后才能确定新稿同名组的派发范围。
	if err := t.recordHandler(c); err != nil {
		return err
	}
	if t.owners.docket.Kind == "ENTRY" && t.owners.docket.RevisionID != t.row.ID {
		return t.nameStore().FreezeReopenedNames(t.ctx, t.Tx, data.ReopenedNames{Revision: t.row.ID, Command: c.ID, Actor: workActor(t.me), At: t.Now})
	}
	return nil
}

// recordHandler 自动开稿和重送均使用办理人，不将退回人误记为经办。
func (t *approvalTicket) recordHandler(c *ent.HcmCommand) error {
	row := *t.owners.docket
	row.RevisionID = t.row.ID
	v := t.Value.Owner
	if v.BindingID != row.OwnerBindingID || int64(v.MemberID) != row.OwnerMember {
		return ErrConflict
	}
	// 每次修订只登记一次同代经办身份。
	exists, err := t.Tx.HcmPerInvolvement.Query().Where(i.TenantID(row.TenantID), i.BookID(row.BookID), i.RevisionID(row.RevisionID),
		i.CaseID(row.CaseID), i.OwnerEpoch(row.OwnerEpoch), i.RoleCode("HANDLER"), i.RoleBindingID(v.BindingID), i.RoleMemberID(row.OwnerMember), i.RolePersonKey(v.PersonKey)).Exist(t.ctx)
	if err != nil || exists {
		return err
	}
	r := perstore.DocketParticipant{Docket: &row, CommandID: c.ID, Actor: v, Role: "HANDLER"}
	return r.Add(t.ctx, t.Tx)
}

// ErrNameRecheck 已批原单须先由独立核对人排除重名，不返回候选人信息。
var ErrNameRecheck = fmt.Errorf("请先由另一位有权人员核对同名员工: %w", ErrConflict)

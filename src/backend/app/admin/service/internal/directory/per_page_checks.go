// 送审前信息只依赖核准岗位、本人登记及当前授权，不写入占用。
package directory

import (
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	job "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
	"slices"
)

// reviewSeats 以本单安排的门店、岗位和日期复用选岗页的余额计算。
func (x *VerifyWork) reviewSeats(out *api.EntryVerificationView) error {
	t, d := x.t, x.Doc
	if !x.Fields.Matrix.Allows("arrange", "balance", false) {
		return nil
	}
	store := t.capacityStore()
	store.Session = x.Account
	offer, err := (data.SelfEntry{Row: d}).ReviewOffer(t.ctx, t.Tx, store, x.Actor.BindingID)
	if err != nil {
		return err
	}
	checkSupervisor(out, offer)
	return x.checkOffer(out, offer.Arrangement.Position, offer.Capacity)
}

// checkSupervisor 导入时允许待选，正式送审前仍须选定实际在职上级。
func checkSupervisor(out *api.EntryVerificationView, offer per.IssueTerms) {
	if offer.Arrangement.Supervisor == "" {
		out.Blockers = append(out.Blockers, "SUPERVISOR")
	}
}

// checkOffer 只查本单公司和门店有效岗位。
func (x *VerifyWork) checkOffer(out *api.EntryVerificationView, position, seat string) error {
	t, d := x.t, x.Doc
	l := perstore.Lookup{Tenant: d.TenantID, Book: d.BookID, Store: t.body.Store, Day: *d.EffectiveOn}
	rows, err := l.PostOptions(t.ctx, t.Tx.Client(), d.CompanyKey)
	if err != nil {
		return err
	}
	// 只投影本次选中岗位，免占单不因零余额被拦截。
	for _, r := range rows {
		if r.PositionKey == position {
			return x.positionBalance(r, seat, out)
		}
	}
	out.Blockers = append(out.Blockers, "CAPACITY")
	return nil
}

// positionBalance 零余额也须显式返回。
func (x *VerifyWork) positionBalance(r *ent.HcmPerPostVersion, seat string, out *api.EntryVerificationView) error {
	balances, err := data.PostBalances(x.t.ctx, x.t.Tx, []*ent.HcmPerPostVersion{r}, *x.Doc.EffectiveOn)
	if err != nil {
		return err
	}
	out.PositionFree = &balances[0].Free
	if seat == "COUNT" && balances[0].Free <= 0 {
		out.Blockers = append(out.Blockers, "CAPACITY")
	}
	return nil
}

// reviewNames 查重冲突在全范围核权之前不返回人数、姓名或门店。
func (x *VerifyWork) reviewNames(state VerifyState, out *api.EntryVerificationView) error {
	t, d := x.t, x.Doc
	m, ok, err := t.nameStore().EntryNameMatchFor(t.ctx, t.Tx, d)
	if err != nil {
		return err
	}
	if !ok || m.State == "CONFLICT" || m.State == "UNIQUE" && len(m.People) == 0 {
		return setMatch(out, "CONTACT", "CONTACT_HR")
	}
	if m.State == "NONE" {
		out.Duplicate = proto.String("NONE")
		return nil
	}
	// 范围按最新强弱证据涉及的所有门店重新核准。
	return x.scopedMatch(state, m, out)
}

// scopedMatch 先按办理方权限核实全部查重门店。
func (x *VerifyWork) scopedMatch(state VerifyState, m data.EntryNameMatch, out *api.EntryVerificationView) error {
	t, d := x.t, x.Doc
	// 读取时按当前核验人重建候选范围，避免将未加载的旧组误判为首次派发时的名单变动。
	op := perstore.Takeover{Docket: d, Next: x.Actor, At: t.Now, Aliases: t.aliases, InProgress: CandidateDockets(t.ctx, t.Tx, d.TenantID)}
	if _, err := t.rebuildDirectNames(&op, m); err != nil {
		return err
	}
	// 关联范围不足时只提示联系有权限的经办人。
	if !t.coversCandidates(t.me, op.Stores) {
		return setMatch(out, "CONTACT", "CONTACT_HR")
	}
	if m.State == "CANDIDATES" {
		if state.DuplicateClear && !t.nameRetry {
			out.Duplicate = proto.String("NONE")
			return nil
		}
		return setMatch(out, "WAIT", "WAIT_HR")
	}
	return x.samePerson(m, out)
}

// setMatch 只有当前确实需要人工处理的类型才阻止送审。
func setMatch(out *api.EntryVerificationView, state, action string) error {
	out.Duplicate = &state
	out.DuplicateActions = []string{action}
	out.Blockers = append(out.Blockers, "DUPLICATE")
	return nil
}

// samePerson 同一根档案在当前雇主的在职关系优先于跨公司关系。
func (x *VerifyWork) samePerson(m data.EntryNameMatch, out *api.EntryVerificationView) error {
	var ids []int64
	for _, p := range m.People {
		ids = append(ids, p.ID)
		if p.CanonicalID != nil {
			ids = append(ids, *p.CanonicalID)
		}
	}
	// 未确认相同账号前只告知办理方式，不展示已有档案原文。
	d := x.Doc
	rows, err := x.t.Tx.HcmPerEmployment.Query().Where(job.TenantID(d.TenantID), job.PersonIDIn(ids...), job.ValidFromLTE(*d.EffectiveOn), job.Or(job.ValidUntilIsNil(), job.ValidUntilGT(*d.EffectiveOn))).All(x.t.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.EmployerKey == d.CompanyKey {
			return setMatch(out, "MOVE", "MOVE")
		}
	}
	return x.existingPerson(ids, len(rows) > 0, out)
}

// existingPerson 已核账号且已沿用该根档案时，按本单继续核验。
func (x *VerifyWork) existingPerson(ids []int64, active bool, out *api.EntryVerificationView) error {
	state := "REHIRE"
	if active {
		state = "EXISTING"
	}
	if x.Doc.PersonID != nil && slices.Contains(ids, *x.Doc.PersonID) {
		out.Duplicate = &state
		return nil
	}
	if !x.canRedirect() {
		return setMatch(out, "CONTACT", "CONTACT_HR")
	}
	return setMatch(out, state, state)
}

// canRedirect 专号可以暂停并交用户管理复核，普通账号不能通过核验页改归属。
func (x *VerifyWork) canRedirect() bool {
	v := &ownershipWork{approvalTicket: x.t, doc: x.Doc}
	if !v.handler() || v.load() != nil {
		return false
	}
	last, proof, err := latestOwnership(v.ctx, v.Tx, v.doc)
	return err == nil && (last == 0 || proof.State == "RESTORED")
}

// reviewSubmission 单据冲突与候选缺失分别给出，执行仍走原审批。
func (p *pageTicket) reviewSubmission(out *api.EntryVerificationView) error {
	t := p.t
	if err := perstore.CheckDocket(t.ctx, t.Tx, p.doc, "SUBMIT"); err != nil {
		if !errors.Is(err, flow.ErrConflict) {
			return err
		}
		out.Blockers = append(out.Blockers, "CONFLICT")
	}
	// 缺原件时不能据此断定审批人失权，等资料齐备后按原审批池筛选。
	if t.pool != nil && t.pool.complete && !slices.Contains(out.Actions, "SUBMIT") && !t.hasPageApprover() {
		out.Blockers = append(out.Blockers, "APPROVER")
	}
	return nil
}

// 资料更正姓名共用同名核对入口：提交留证派发，批准前核清并在候选变化时重派。
package directory

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// SetMaterials 为当前资料事务装配企业资料仓储，后续同名核对和批准采用共用同一份密钥。
func (p *ProfileSession) SetMaterials(store data.SecretRepo) {
	p.x.profileStore = store
}

// profileNameStore 优先取本次审批资料仓储，资料事务提交时复用平台装配的密钥。
func (t *approvalTicket) profileNameStore() data.SecretRepo {
	if store := t.nameStore(); store.Keys != nil {
		return store
	}
	return t.profileStore
}

// settleProfileNames 提交事务内为姓名更正写当前代空组证据或派发整组同名任务。
func (t *approvalTicket) settleProfileNames(command int64) error {
	p := t.body.Profile
	if p == nil || p.Field != "NAME" {
		return nil
	}
	store := t.profileNameStore()
	if store.Keys == nil || t.owners == nil || t.owners.docket == nil {
		return ErrConflict
	}
	in := data.NameSourceInput{Docket: t.owners.docket, Store: store, At: t.Now}
	return in.SettleProfileNames(t.ctx, t.Tx, command)
}

// profileNameAdapter 资料密文由仓储读取，实时授权由目录按本次登录核准。
type profileNameAdapter struct{ data.ProfileNameSource }

// init 资料更正只注册一次，禁止同类别被其他来源覆盖。
func init() {
	if err := data.RegisterNameSource("IDENTITY", profileNameAdapter{}); err != nil {
		panic(err)
	}
}

// NameViewGrant 每次取件都重建实际办理人的成员身份、授权来源和候选门店。
func (profileNameAdapter) NameViewGrant(ctx context.Context, tx *ent.Tx, in data.NameSourceInput, r per.ViewRoute) (per.ViewGrant, error) {
	a := in.Store.Session
	snap, err := materialSnapshot(ctx, tx, r.Tenant)
	if err != nil {
		return per.ViewGrant{}, err
	}
	k := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, Choice: a.Choice, At: snap.Now}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), k)
	if err != nil {
		return per.ViewGrant{}, ErrForbidden
	}
	// 核对人登录和当前绑定均须与原任务一致。
	x := &workSession{ctx: ctx, team: team, me: team.Members[a.MembershipID], Editor: roles.Editor{Tx: tx, Actor: a, AccountSnapshot: snap}}
	if x.me == nil || x.me.BindingID != r.Binding || x.me.Person != in.Command.Check.Grant.Actor {
		return per.ViewGrant{}, ErrForbidden
	}
	return x.profileNameGrant(in, r)
}

// profileNameGrant 从原任务池行恢复单一来源并复用共用门店范围判断。
func (x *workSession) profileNameGrant(in data.NameSourceInput, r per.ViewRoute) (per.ViewGrant, error) {
	pool, err := x.Tx.HcmPerTaskPool.Get(x.ctx, r.Pool)
	if err != nil {
		return per.ViewGrant{}, ErrForbidden
	}
	q := NameReview{Command: in.Command, Source: data.ReviewSource{Pool: pool.ID, Version: pool.Version, Key: pool.SourceKey, Basis: pool.BasisDigest}}
	if err = q.Source.Require(x.ctx, x.Tx, r.Tenant, q.claim()); err != nil {
		return per.ViewGrant{}, err
	}
	// 原单不再待批时，即使池行尚在也不能核看。
	t, err := dispatchTicket(x.ctx, x.Tx, x, data.NameDispatch{Docket: in.Docket, Set: q.Command.Set, At: x.Now})
	if err != nil || t.row.ApprovalState != "PENDING" || t.record.CurrentNo != t.row.RevisionNo {
		return per.ViewGrant{}, ErrForbidden
	}
	return t.nameGrant(q, r)
}

// profileNameGroup 共用来源重建整组，缺少来源或出现其他人的同证命中均不可继续。
func (in nameRefreshInput) profileNameGroup(d *ent.HcmPerDocket) (nameRefreshState, error) {
	rows, err := in.active(d)
	if err != nil {
		return nameRefreshState{}, err
	}
	st, err := in.rebuild(d, rows)
	if err != nil {
		return st, err
	}
	return in.currentProfileGroup(d, st)
}

// currentProfileGroup 未注册来源和同证冲突都不属于可放行的空组。
func (in nameRefreshInput) currentProfileGroup(d *ent.HcmPerDocket, st nameRefreshState) (nameRefreshState, error) {
	var err error
	if st.src == nil {
		return st, ErrConflict
	}
	for _, c := range st.set.Rows {
		if c.Strong {
			return st, ErrConflict
		}
	}
	// 原核对人失去全部资格也要重派，不能只比较候选摘要。
	if !st.changed {
		dispatch := data.NameDispatch{Docket: d, Set: st.set, At: in.at}
		ok, checkErr := CurrentNameReviewers(in.ticket.ctx, in.ticket.Tx, dispatch, st.rows)
		st.changed, err = !ok, checkErr
	}
	return st, err
}

// profileNamesReady 全组逐个核清且仍在原代才允许批准。
func (t *approvalTicket) profileNamesReady() error {
	if t.body.Profile.Field != "NAME" {
		return nil
	}
	if t.owners == nil || t.owners.docket == nil {
		return ErrConflict
	}
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	// 以审批锁内最新候选为准，拒绝过期组。
	st, err := in.profileNameGroup(t.owners.docket)
	if err != nil {
		return err
	}
	if st.changed || len(st.rows) != len(st.set.Rows) {
		return ErrConflict
	}
	return t.checkProfileGroup(st)
}

// checkProfileGroup 每一候选必须有独立异人结论，不能用另一人的结论补位。
func (t *approvalTicket) checkProfileGroup(st nameRefreshState) error {
	ids := map[int64]bool{}
	for _, c := range st.set.Rows {
		ids[c.ID] = true
	}
	for _, row := range st.rows {
		if !t.profileNamePassed(row, st) || !ids[*row.CandidateID] {
			return ErrConflict
		}
		delete(ids, *row.CandidateID)
	}
	return nil
}

// profileNamePassed 逐行核实整组摘要和经办链回避。
func (t *approvalTicket) profileNamePassed(row *ent.HcmPerReview, st nameRefreshState) bool {
	return row.CandidateID != nil && row.SetDigest != nil && *row.SetDigest == st.set.Digest() && row.MatchEpoch != nil && *row.MatchEpoch == st.set.Epoch &&
		nameReviewPassed(row) && row.CheckActorKey != nil && !t.owners.excluded(*row.CheckActorKey, t.aliases) &&
		(row.CheckPrincipalKey == nil || !t.owners.excluded(*row.CheckPrincipalKey, t.aliases))
}

// prepareProfileNames 批准前独立持锁重派，使原审批拒绝时仍能保留新任务。
func (w Workflow) prepareProfileNames(ctx context.Context, id int64, q *api.PersonnelApprovalAction) error {
	if q == nil || q.Action != "APPROVE" {
		return nil
	}
	return w.runPERAction(ctx, id, true, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
		if err != nil || len(rows) != 1 {
			return err
		}
		t := rows[0]
		p := t.body.Profile
		if p == nil || p.Field != "NAME" || t.Value.State != "PENDING" || t.row.ApprovalState != "PENDING" {
			return nil
		}
		// 只有原步骤实际审批人能触发重派。
		if err = t.selectRule(); err != nil || !t.canAct("APPROVE") || t.owners == nil || t.owners.docket == nil {
			return nil
		}
		in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
		return in.refreshProfile(t.owners.docket)
	})
}

// refreshProfile 共用旧组失效和升代机制，继续使用原提交命令留证。
func (in nameRefreshInput) refreshProfile(d *ent.HcmPerDocket) error {
	t := in.ticket
	st, err := in.profileNameGroup(d)
	if err != nil || !st.changed {
		return err
	}
	evidence, err := t.Tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionID(d.RevisionID),
		ev.EventKey("NAME_SET"), ev.Edition(d.MatchEpoch)).Only(t.ctx)
	if err != nil {
		return ErrConflict
	}
	return in.replaceProfileNames(d, st.rows, evidence.CommandID)
}

// replaceProfileNames 失效和重派同一事务提交，不推进审批步骤。
func (in nameRefreshInput) replaceProfileNames(d *ent.HcmPerDocket, rows []*ent.HcmPerReview, command int64) error {
	t := in.ticket
	if err := in.expire(d, rows); err != nil {
		return err
	}
	next, err := in.nextDocket(d)
	if err != nil {
		return err
	}
	input := data.NameSourceInput{Docket: next, Store: in.store, At: t.Now}
	return input.SettleProfileNames(t.ctx, t.Tx, command)
}

// profileRedispatchAllowed 只允许仍具全部在职工作更正资格的现任经办为本稿补派。
func (t *approvalTicket) profileRedispatchAllowed() bool {
	p, d := t.body.Profile, t.owners.docket
	if p == nil || p.Field != "NAME" || d == nil || d.Kind != "IDENTITY" || d.RevisionID != t.row.ID || !t.currentOwner() || t.row.ApprovalState != "PENDING" {
		return false
	}
	session := ProfileSession{x: t.workSession}
	works, err := session.Works(p.Person, t.Now)
	if err != nil || len(works) == 0 || t.profileCurrent(p) != nil {
		return false
	}
	// 仅实际办理人符合身份与当前授权的同一完整来源可重派。
	grants, err := session.Grants(p.Action, p.Subject, works, profileEditFields(p.Field))
	if err != nil {
		return false
	}
	for _, g := range grants {
		if g.Covers(p.Action, profileWorkIDList(works)) && g.Independent(t.aliases, []string{p.Subject}) {
			return true
		}
	}
	return false
}

// reissueProfileNames 全组受阻才可按本稿当前资料重新派发，禁止部分重置已核结论。
func (t *approvalTicket) reissueProfileNames(d *ent.HcmPerDocket, rows []*ent.HcmPerReview, command int64) error {
	in := nameRefreshInput{ticket: t, store: t.profileNameStore(), at: t.Now}
	active, err := in.active(d)
	if err != nil {
		return err
	}
	if len(active) != len(rows) || len(rows) == 0 || in.store.Keys == nil {
		return ErrConflict
	}
	return in.replaceProfileNames(d, active, command)
}

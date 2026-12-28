// 资料更正姓名共用同名核对入口：提交留证派发，批准前核清并在候选变化时重派。
package directory

import (
	"context"
	"sort"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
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
	if store.Keys == nil {
		return nil
	}
	if t.owners == nil || t.owners.docket == nil {
		return ErrConflict
	}
	return store.SettleProfileNames(t.ctx, t.Tx, t.owners.docket, command, t.Now)
}

// profileNamesReady 批准前要求最新候选组与有效核对行摘要一致且全部异人通过。
func (t *approvalTicket) profileNamesReady() error {
	p := t.body.Profile
	if p == nil || p.Field != "NAME" {
		return nil
	}
	if t.owners == nil || t.owners.docket == nil {
		return ErrConflict
	}
	store := t.profileNameStore()
	if store.Keys == nil {
		return ErrConflict
	}
	d := t.owners.docket
	state, err := data.ProfileNameCheck(t.ctx, t.Tx, d, store, t.Now)
	if err != nil {
		return err
	}
	if state.State == "UNIQUE" || state.State == "CONFLICT" {
		return ErrConflict
	}
	rows, err := t.Tx.HcmPerReview.Query().Where(review.TenantID(d.TenantID), review.BookID(d.BookID), review.RevisionID(d.RevisionID),
		review.Kind("NAME"), review.MatchEpoch(d.MatchEpoch), review.StateNEQ("INVALID")).Order(ent.Asc(review.FieldID)).All(t.ctx)
	if err != nil {
		return err
	}
	if state.State == "NONE" {
		if len(rows) != 0 {
			return ErrConflict
		}
		return nil
	}
	if len(rows) != len(state.CandidateIDs) || state.Digest == "" {
		return ErrConflict
	}
	return t.checkProfileNameRows(rows, state)
}

// checkProfileNameRows 逐行核对候选摘要、独立办理人和回避关系，旧代结论不能沿用。
func (t *approvalTicket) checkProfileNameRows(rows []*ent.HcmPerReview, state data.ProfileNameState) error {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.CandidateID == nil || row.SetDigest == nil || *row.SetDigest != state.Digest || !nameReviewPassed(row) ||
			row.CheckActorKey == nil || t.owners.excluded(*row.CheckActorKey, t.aliases) {
			return ErrConflict
		}
		if row.CheckPrincipalKey != nil && t.owners.excluded(*row.CheckPrincipalKey, t.aliases) {
			return ErrConflict
		}
		ids = append(ids, *row.CandidateID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i := range ids {
		if ids[i] != state.CandidateIDs[i] {
			return ErrConflict
		}
	}
	return nil
}

// prepareProfileNames 批准尝试前在独立事务补齐最新同名待核组，审批本身保持原步骤。
func (w Workflow) prepareProfileNames(ctx context.Context, id int64, q *api.PersonnelApprovalAction) error {
	if q == nil || q.Action != "APPROVE" {
		return nil
	}
	return w.runPERAction(ctx, id, true, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
		if err != nil || len(rows) != 1 {
			return nil
		}
		t := rows[0]
		p := t.body.Profile
		if p == nil || p.Field != "NAME" || t.Value.State != "PENDING" || t.row.ApprovalState != "PENDING" {
			return nil
		}
		if err = t.selectRule(); err != nil || !t.canAct("APPROVE") || t.owners == nil || t.owners.docket == nil {
			return nil
		}
		store := t.profileNameStore()
		if store.Keys == nil {
			return nil
		}
		_, err = store.RefreshProfileNames(t.ctx, t.Tx, t.owners.docket, t.Now)
		return err
	})
}

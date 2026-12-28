// 人员新增或档案归并后按最新全集作废并重派受影响的入职同名组。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"

	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameRefreshInput 一次触发内共用的命令、资料仓储和时刻。
type nameRefreshInput struct {
	ticket  *approvalTicket
	store   data.SecretRepo
	trigger *ent.HcmPerPerson
	cmd     int64
	at      time.Time
}

// nameRefreshState 一个原单重查后的当前组和是否已变化。
type nameRefreshState struct {
	supplement *nameSupplementPlan // 经办另交的核实依据
	pools      *namePoolChange     // 未决来源复核计划
	src        data.NameSource
	set        perstore.CandidateSet
	rows       []*ent.HcmPerReview
	changed    bool
}

// refreshOtherNames 只重查同企业尚未入职的在办入职单，已是新人的本单不重查自己。
func (t *approvalTicket) refreshOtherNames(trigger *ent.HcmPerPerson, cmd int64) error {
	if t == nil || t.ticket == nil || t.workSession == nil || t.Tx == nil || trigger == nil || cmd <= 0 {
		return data.ErrPERDependency
	}
	store := t.nameStore()
	if store.Keys == nil {
		return data.ErrPERDependency
	}
	in := nameRefreshInput{ticket: t, store: store, trigger: trigger, cmd: cmd, at: t.Now}
	return in.run()
}

// run 批量读取在办原单、修订和现有同名组，逐单比对后重派变化组。
func (in nameRefreshInput) run() error {
	dockets, err := in.dockets()
	if err != nil {
		return err
	}
	batch, err := in.loadNameBatch(dockets)
	if err != nil {
		return err
	}
	// 仅对确认发生变化的单据执行有条件的写入，避免按全企业每张原单重新查库。
	changes, err := batch.changes(in, dockets)
	if err != nil {
		return err
	}
	for _, item := range changes {
		if err = in.redispatch(item.docket, item.state); err != nil {
			return err
		}
	}
	return nil
}

// dockets 取送审前、在审或批准后仍未办成的入职原单。
func (in nameRefreshInput) dockets() ([]*ent.HcmPerDocket, error) {
	return in.ticket.Tx.HcmPerDocket.Query().Where(dk.TenantID(in.ticket.row.TenantID), dk.Kind("ENTRY"),
		dk.PersonIDIsNil(), dk.RevisionIDNEQ(in.trigger.RevisionID), dk.StageIn("VERIFY", "PENDING", "ARRIVAL", "BLOCKED")).Order(ent.Asc(dk.FieldID)).All(in.ticket.ctx)
}

// nameRefreshStage 在审期间继续补核，不推进或重开审批。
func nameRefreshStage(approval, stage string) bool {
	if approval == "PENDING" {
		return stage == "PENDING"
	}
	if approval == "DRAFT" {
		return stage == "VERIFY"
	}
	return approval == "APPROVED" && (stage == "ARRIVAL" || stage == "BLOCKED")
}

// rebuild 由来源适配器重建当前组并与冻结摘要比对。
func (in nameRefreshInput) rebuild(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) (nameRefreshState, error) {
	review := nameReviewSeed(d, rows)
	src, srcDoc, err := data.NameSourceForReview(in.ticket.ctx, in.ticket.Tx.Client(), review)
	if err != nil {
		return nameRefreshState{}, err
	}
	if src == nil || srcDoc == nil || srcDoc.ID != d.ID {
		return nameRefreshState{}, ErrConflict
	}
	// 来源原单必须就是当前原单，再按最新资料重建整组。
	_, set, err := in.sourceSet(src, review, d)
	if err != nil {
		return nameRefreshState{}, err
	}
	st := nameRefreshState{src: src, set: set, rows: rows}
	return markNameRefresh(st, rows), nil
}

// nameReviewSeed 有当前组时沿用首行核对行，没有时只按原单定位来源。
func nameReviewSeed(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) *ent.HcmPerReview {
	if len(rows) > 0 {
		return rows[0]
	}
	return &ent.HcmPerReview{TenantID: d.TenantID, BookID: d.BookID, RevisionID: d.RevisionID, Kind: "NAME"}
}

// sourceSet 用已注册来源适配器重查条件与候选全集。
func (in nameRefreshInput) sourceSet(src data.NameSource, review *ent.HcmPerReview, d *ent.HcmPerDocket) (data.CandidateQuery, perstore.CandidateSet, error) {
	input := data.NameSourceInput{Review: review, Docket: d, Store: in.store, At: in.at}
	q, err := src.Query(in.ticket.ctx, in.ticket.Tx, input)
	if err != nil {
		return data.CandidateQuery{}, perstore.CandidateSet{}, err
	}
	set, err := src.Candidates(in.ticket.ctx, in.ticket.Tx, input, q)
	if err != nil {
		return data.CandidateQuery{}, perstore.CandidateSet{}, err
	}
	return q, set, nil
}

// markNameRefresh 空组只有出现新候选才算变化，已有组比对整组摘要。
func markNameRefresh(st nameRefreshState, rows []*ent.HcmPerReview) nameRefreshState {
	if len(rows) == 0 {
		st.changed = len(st.set.Rows) > 0
		return st
	}
	st.changed = rows[0].SetDigest == nil || st.set.Digest() != *rows[0].SetDigest
	return st
}

// redispatch 同一事务作废旧组、升组代并创建新一代核对行和任务池。
func (in nameRefreshInput) redispatch(d *ent.HcmPerDocket, st nameRefreshState) error {
	if data.NameOutcome(st.set.Rows) == "CONFLICT" {
		return ErrConflict
	}
	if err := in.expire(d, st.rows); err != nil {
		return err
	}
	next, err := in.nextDocket(d)
	if err != nil {
		return err
	}
	// 新代重新取候选和来源，旧代任务池不再使用。
	return in.writeNext(st, next)
}

// nextDocket 按锁内版本升一个代次并返回新快照。
func (in nameRefreshInput) nextDocket(d *ent.HcmPerDocket) (*ent.HcmPerDocket, error) {
	n, err := in.ticket.Tx.HcmPerDocket.Update().Where(dk.ID(d.ID), dk.TenantID(d.TenantID), dk.Version(d.Version), dk.MatchEpoch(d.MatchEpoch)).
		AddMatchEpoch(1).AddVersion(1).SetUpdatedAt(in.at).Save(in.ticket.ctx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, roles.ErrConflict
	}
	next := *d
	next.MatchEpoch, next.Version = d.MatchEpoch+1, d.Version+1
	return &next, nil
}

// writeNext 按新代次重建摘要后派发来源并写新组。
func (in nameRefreshInput) writeNext(st nameRefreshState, next *ent.HcmPerDocket) error {
	set := st.set
	set.Epoch = next.MatchEpoch
	if data.NameOutcome(set.Rows) != "CANDIDATES" {
		return in.store.FreezeUnassigned(in.ticket.ctx, in.ticket.Tx, data.NameReviewWrite{Docket: next, Set: set, Cmd: in.cmd, At: in.at})
	}
	// 来源按新代候选集重算，合格人为空时写受阻行。
	sources, err := DispatchNameReviewers(in.ticket.ctx, in.ticket.Tx, data.NameDispatch{Docket: next, Set: set, At: in.at})
	if err != nil {
		return err
	}
	return in.store.WriteNameReviews(in.ticket.ctx, in.ticket.Tx,
		data.NameReviewWrite{Docket: next, Set: set, Sources: sources, Cmd: in.cmd, At: in.at})
}

// expire 只核销旧组状态并关闭池，不清除原意见、证明和核看记录。
func (in nameRefreshInput) expire(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) error {
	if len(rows) == 0 {
		return nil
	}
	ids := nameReviewIDs(rows)
	// 旧组只标失效，原意见、证据和核看记录仍保留。
	n, err := in.ticket.Tx.HcmPerReview.Update().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.IDIn(ids...), r.StateNEQ("INVALID")).
		SetState("INVALID").SetUpdatedAt(in.at).AddVersion(1).Save(in.ticket.ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return roles.ErrConflict
	}
	return in.closeNameSources(d, ids)
}

// nameReviewIDs 提取本次已锁定的整组编号。
func nameReviewIDs(rows []*ent.HcmPerReview) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

// closeNameSources 旧核对凭据只能回查，换稿后立即关闭原件访问和办理来源。
func (in nameRefreshInput) closeNameSources(d *ent.HcmPerDocket, ids []int64) error {
	_, err := in.ticket.Tx.HcmPerTaskPool.Update().Where(pool.TenantID(d.TenantID), pool.BookID(d.BookID), pool.ReviewIDIn(ids...), pool.ClosedAtIsNil()).
		SetClosedAt(in.at).SetUpdatedAt(in.at).AddVersion(1).Save(in.ticket.ctx)
	return err
}

// active 更正重派须锁定本修订全部有效候选，拒绝仅重置一部分受阻行。
func (in nameRefreshInput) active(d *ent.HcmPerDocket) ([]*ent.HcmPerReview, error) {
	return in.ticket.Tx.HcmPerReview.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.RevisionID(d.RevisionID),
		r.Kind("NAME"), r.StateNEQ("INVALID")).Order(r.ByID()).ForUpdate().All(in.ticket.ctx)
}

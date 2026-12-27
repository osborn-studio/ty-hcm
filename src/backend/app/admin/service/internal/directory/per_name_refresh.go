// 人员新增或档案归并后按最新全集作废并重派受影响的入职同名组。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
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
	src     data.NameSource
	review  *ent.HcmPerReview
	query   data.CandidateQuery
	set     perstore.CandidateSet
	rows    []*ent.HcmPerReview
	changed bool
}

// refreshOtherNames 只重查同企业尚未入职的在办入职单，已是新人的本单不重查自己。
func (t *approvalTicket) refreshOtherNames(trigger *ent.HcmPerPerson, cmd int64) error {
	if t == nil || t.Tx == nil || trigger == nil || cmd <= 0 {
		return nil
	}
	store := t.nameStore()
	if store.Keys == nil {
		return nil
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
	for _, d := range dockets {
		// 新人自己的原单不能因本人建档而作废自己的核对组。
		if d.RevisionID == in.trigger.RevisionID {
			continue
		}
		if err = in.one(d); err != nil {
			return err
		}
	}
	return nil
}

// dockets 只要尚未入职且处于送审待核或批准后待到岗的入职原单。
func (in nameRefreshInput) dockets() ([]*ent.HcmPerDocket, error) {
	return in.ticket.Tx.HcmPerDocket.Query().Where(dk.TenantID(in.ticket.row.TenantID), dk.Kind("ENTRY"),
		dk.PersonIDIsNil(), dk.StageIn("VERIFY", "ARRIVAL", "BLOCKED")).Order(ent.Asc(dk.FieldID)).All(in.ticket.ctx)
}

// one 先核审批状态，再判断当前同名组是否已随新候选或归并变化。
func (in nameRefreshInput) one(d *ent.HcmPerDocket) error {
	row, err := in.ticket.Tx.HcmRevision.Get(in.ticket.ctx, d.RevisionID)
	if err != nil || !nameRefreshStage(row.ApprovalState, d.Stage) {
		return err
	}
	rows, err := in.active(d)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		ok, err := in.hasSet(d)
		if err != nil || !ok {
			return err
		}
	}
	st, err := in.rebuild(d, rows)
	if err != nil || !st.changed {
		return err
	}
	return in.redispatch(d, st)
}

// nameRefreshStage 草稿只在待核验重查，已批准只在待到岗或受阻时补核。
func nameRefreshStage(approval, stage string) bool {
	if approval == "DRAFT" {
		return stage == "VERIFY"
	}
	return approval == "APPROVED" && (stage == "ARRIVAL" || stage == "BLOCKED")
}

// active 读取当前修订未失效的同名组，已失效旧组只作追溯。
func (in nameRefreshInput) active(d *ent.HcmPerDocket) ([]*ent.HcmPerReview, error) {
	return in.ticket.Tx.HcmPerReview.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.RevisionID(d.RevisionID),
		r.Kind("NAME"), r.StateNEQ("INVALID")).Order(r.ByID()).ForUpdate().All(in.ticket.ctx)
}

// hasSet 已提交过查重的空组仍留有当前代 NAME_SET 证据，不能当作从未核对。
func (in nameRefreshInput) hasSet(d *ent.HcmPerDocket) (bool, error) {
	return in.ticket.Tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionID(d.RevisionID),
		ev.EventKey("NAME_SET"), ev.Edition(d.MatchEpoch)).Exist(in.ticket.ctx)
}

// rebuild 由来源适配器重建当前组并与冻结摘要比对。
func (in nameRefreshInput) rebuild(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) (nameRefreshState, error) {
	review := &ent.HcmPerReview{TenantID: d.TenantID, BookID: d.BookID, RevisionID: d.RevisionID, Kind: "NAME"}
	if len(rows) > 0 {
		review = rows[0]
	}
	src, srcDoc, err := data.NameSourceForReview(in.ticket.ctx, in.ticket.Tx.Client(), review)
	if err != nil || srcDoc == nil || srcDoc.ID != d.ID {
		return nameRefreshState{}, nil
	}
	input := data.NameSourceInput{Review: review, Docket: d, Store: in.store, At: in.at}
	q, err := src.Query(in.ticket.ctx, in.ticket.Tx, input)
	if err != nil {
		return nameRefreshState{}, err
	}
	set, err := src.Candidates(in.ticket.ctx, in.ticket.Tx, input, q)
	if err != nil {
		return nameRefreshState{}, err
	}
	st := nameRefreshState{src: src, review: review, query: q, set: set, rows: rows}
	if len(rows) == 0 {
		st.changed = len(set.Rows) > 0
		return st, nil
	}
	st.changed = rows[0].SetDigest == nil || set.Digest() != *rows[0].SetDigest
	return st, nil
}

// redispatch 同一事务作废旧组、升组代并创建新一代核对行和任务池。
func (in nameRefreshInput) redispatch(d *ent.HcmPerDocket, st nameRefreshState) error {
	if err := in.expire(d, st.rows); err != nil {
		return err
	}
	n, err := in.ticket.Tx.HcmPerDocket.Update().Where(dk.ID(d.ID), dk.TenantID(d.TenantID), dk.Version(d.Version), dk.MatchEpoch(d.MatchEpoch)).
		AddMatchEpoch(1).AddVersion(1).SetUpdatedAt(in.at).Save(in.ticket.ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return roles.ErrConflict
	}
	next := *d
	next.MatchEpoch, next.Version = d.MatchEpoch+1, d.Version+1
	input := data.NameSourceInput{Review: st.review, Docket: &next, Store: in.store, At: in.at}
	set, err := st.src.Candidates(in.ticket.ctx, in.ticket.Tx, input, st.query)
	if err != nil {
		return err
	}
	sources, err := DispatchNameReviewers(in.ticket.ctx, in.ticket.Tx, data.NameDispatch{Docket: &next, Set: set, At: in.at})
	if err != nil {
		return err
	}
	return in.store.WriteNameReviews(in.ticket.ctx, in.ticket.Tx, &next, set, sources, in.cmd, in.at)
}

// expire 只核销旧组状态并关闭池，不清除原意见、证明和核看记录。
func (in nameRefreshInput) expire(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	n, err := in.ticket.Tx.HcmPerReview.Update().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.IDIn(ids...), r.StateNEQ("INVALID")).
		SetState("INVALID").SetUpdatedAt(in.at).AddVersion(1).Save(in.ticket.ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return roles.ErrConflict
	}
	_, err = in.ticket.Tx.HcmPerTaskPool.Update().Where(pool.TenantID(d.TenantID), pool.BookID(d.BookID), pool.ReviewIDIn(ids...), pool.ClosedAtIsNil()).
		SetClosedAt(in.at).SetUpdatedAt(in.at).AddVersion(1).Save(in.ticket.ctx)
	return err
}

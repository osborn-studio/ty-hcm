// 审批前按最新密封姓名证件重建候选全集，旧组失效与升代重派在同一事务完成。
package data

import (
	"context"
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	dk "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryNameCurrent 按本单最新密封资料重建当前候选全集与完整摘要，不写库。
func (r SecretRepo) EntryNameCurrent(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, at time.Time) (EntryNameMatch, perstore.CandidateSet, bool, error) {
	if tx == nil || d == nil || at.IsZero() {
		return EntryNameMatch{}, perstore.CandidateSet{}, true, roles.ErrConflict
	}
	if r.Keys == nil {
		return EntryNameMatch{}, perstore.CandidateSet{}, false, nil
	}
	q, ok, err := r.entryNameQuery(ctx, tx, d)
	if err != nil || !ok {
		return EntryNameMatch{}, perstore.CandidateSet{}, true, err
	}
	m, cands, err := entryMatches(ctx, tx, q)
	if err != nil {
		return EntryNameMatch{}, perstore.CandidateSet{}, true, err
	}
	set, err := r.entryNameSetFor(ctx, tx, d, cands, m.People, at)
	return m, set, true, err
}

// entryNameSetFor 把候选现行工作和照片状态并入同一摘要，口径与首次派发一致。
func (r SecretRepo) entryNameSetFor(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate, people []*ent.HcmPerPerson, at time.Time) (perstore.CandidateSet, error) {
	copies, err := loadNameCopyBatch(ctx, tx, d, people)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	for i := range cands {
		if copies.has(cands[i].ID) {
			cands[i].Photo = "AVAILABLE"
		}
	}
	return entryNameSet(ctx, tx, d, cands, at)
}

// ReissueEntryNames 作废旧结论、保留旧证据、升代并按最新全集重新派发，核清前不推进审批。
func (r SecretRepo) ReissueEntryNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, at time.Time, command int64) (*ent.HcmPerDocket, error) {
	if tx == nil || d == nil || command <= 0 || at.IsZero() || d.MatchEpoch >= math.MaxInt32 {
		return nil, roles.ErrConflict
	}
	if err := r.expireEntryNames(ctx, tx, d, at); err != nil {
		return nil, err
	}
	next, err := tx.HcmPerDocket.UpdateOne(d).Where(dk.Version(d.Version), dk.MatchEpoch(d.MatchEpoch)).
		AddMatchEpoch(1).AddVersion(1).SetUpdatedAt(at).Save(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	if err = r.writeEntryNameSet(ctx, tx, next, at, command); err != nil {
		return nil, err
	}
	if err = r.dispatchEntryNames(ctx, tx, next, at, command); err != nil {
		return nil, err
	}
	return next, nil
}

// expireEntryNames 旧候选行只失效不多写，旧池同步关闭且原证据保持可查。
func (r SecretRepo) expireEntryNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, at time.Time) error {
	ids, err := tx.HcmPerReview.Query().Where(rv.TenantID(d.TenantID), rv.BookID(d.BookID), rv.RevisionID(d.RevisionID),
		rv.Kind("NAME"), rv.StateNEQ("INVALID")).ForUpdate().IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	n, err := tx.HcmPerReview.Update().Where(rv.IDIn(ids...), rv.StateNEQ("INVALID")).
		SetState("INVALID").AddVersion(1).Save(ctx)
	if err != nil || n != len(ids) {
		return roles.ErrConflict
	}
	_, err = tx.HcmPerTaskPool.Update().Where(p.TenantID(d.TenantID), p.BookID(d.BookID), p.ReviewIDIn(ids...), p.ClosedAtIsNil()).
		SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Save(ctx)
	return err
}

// writeEntryNameSet 新代证据引用本次重派命令，归并链与候选重建保持同源。
func (r SecretRepo) writeEntryNameSet(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, at time.Time, command int64) error {
	q, ok, err := r.entryNameQuery(ctx, tx, d)
	if err != nil || !ok {
		return roles.ErrConflict
	}
	m, _, err := entryMatches(ctx, tx, q)
	if err != nil {
		return err
	}
	actor, err := r.entryReissueActor(ctx, tx, d)
	if err != nil {
		return err
	}
	rev, err := tx.HcmRevision.Get(ctx, d.RevisionID)
	if err != nil {
		return roles.ErrConflict
	}
	aliases, err := tenantAliases(ctx, tx, d.TenantID)
	if err != nil {
		return err
	}
	cmd, err := tx.HcmCommand.Get(ctx, command)
	if err != nil {
		return roles.ErrConflict
	}
	op := perstore.Takeover{Docket: d, At: at, Officer: actor, Next: actor, Aliases: aliases, InProgress: FirstDockets}
	return op.FirstNames(ctx, tx, cmd, perstore.FirstMatch{Outcome: m.State, People: m.People, Source: d.BasisDigest, Version: rev.Version})
}

// dispatchEntryNames 新代按最新全集重派，缺合格来源时整笔回滚而非留下死组。
func (r SecretRepo) dispatchEntryNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, at time.Time, command int64) error {
	q, ok, err := r.entryNameQuery(ctx, tx, d)
	if err != nil || !ok {
		return roles.ErrConflict
	}
	m, cands, err := entryMatches(ctx, tx, q)
	if err != nil {
		return err
	}
	actor, err := r.entryReissueActor(ctx, tx, d)
	if err != nil {
		return err
	}
	if err = r.dispatchNames(ctx, tx, nameSubmit{Docket: d, Actor: actor, Command: command, At: at}, nameHit{match: m, cands: cands}); err != nil {
		return err
	}
	if m.State != "CANDIDATES" || len(m.People) == 0 {
		return nil
	}
	n, err := tx.HcmPerReview.Query().Where(rv.TenantID(d.TenantID), rv.BookID(d.BookID), rv.RevisionID(d.RevisionID),
		rv.Kind("NAME"), rv.MatchEpoch(d.MatchEpoch), rv.State("PENDING")).Count(ctx)
	if err != nil || n != len(m.People) {
		return roles.ErrConflict
	}
	return nil
}

// entryReissueActor 取本单锁内现任经办身份，只用于证据与派发留痕。
func (r SecretRepo) entryReissueActor(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (flow.Actor, error) {
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if err != nil || b.PersonKey == "" {
		return flow.Actor{}, roles.ErrConflict
	}
	return flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: b.PersonKey}, nil
}

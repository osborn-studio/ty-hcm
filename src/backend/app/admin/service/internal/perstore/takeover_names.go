// 接手后依同名完整组撤销旧资格，新组保留候选与照片状态，结论全部重新核对。
package perstore

import (
	"context"
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// NameSource 同名核对使用一份完整当前授权。
type NameSource struct {
	Actor  flow.Actor // 有资格的实际人。
	Source string     // 授权行或委托依据。
	Digest string     // 授权版本与成员。
}

// known 只允许无执行的在办稿，或已批准且尚未实际执行的入职。
func (s *Takeover) known() bool {
	for _, e := range s.Parties.Executions {
		if e.RevisionID == s.Revision.ID {
			return s.Revision.ApprovalState == "APPROVED" && (e.State == "READY" || e.State == "BLOCKED") && e.TerminateCommandID == nil
		}
	}
	return s.Revision.ApprovalState != "APPROVED"
}

// excludes 原单和改期的历次经办均须回避。
func (s *Takeover) excludes(key string) bool {
	q := takeoverInput{aliases: s.Aliases, candidate: flow.Actor{PersonKey: key}}
	return q.includesParty(s.Parties.Handlers...)
}

// ReadNames 同名组属于原单，退回或撤回开稿并不会复制旧稿的核对记录。
func (s *Takeover) ReadNames(ctx context.Context, tx *ent.Tx) error {
	d := s.Docket
	ids, err := tx.HcmRevision.Query().Where(v.TenantID(d.TenantID), v.BookID(d.BookID), v.CaseID(d.CaseID)).IDs(ctx)
	// 同根改期是独立原单，不得借其同名结论或候选。
	if err != nil {
		return err
	}
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.RevisionIDIn(ids...),
		r.Kind("NAME")).Order(ent.Asc(r.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	return s.nameGroup(rows)
}

// nameGroup 已失效的核对人仍须回避，只有同一有效组的候选可重派或核验。
func (s *Takeover) nameGroup(rows []*ent.HcmPerReview) error {
	s.Names, s.priorNames = nil, nil
	for _, row := range rows {
		// 历史证据不混入现行的候选范围。
		if row.State == "INVALID" {
			s.priorNames = append(s.priorNames, row)
			continue
		}
		if row.MatchEpoch == nil || *row.MatchEpoch != s.Docket.MatchEpoch || row.SetDigest == nil || row.CandidateID == nil || row.Generation == math.MaxInt32 {
			return flow.ErrConflict
		}
		// 同一代的依据必须唯一，不能把不同修订的部分候选拼成一组。
		if len(s.Names) > 0 && (*row.SetDigest != *s.Names[0].SetDigest || row.RevisionID != s.Names[0].RevisionID) {
			return flow.ErrConflict
		}
		s.Names = append(s.Names, row)
	}
	// 有过同名组却找不到现行依据时不能按无候选放行。
	if len(s.Names) == 0 && (len(rows) != 0 || s.Docket.MatchEpoch > 1) {
		return flow.ErrConflict
	}
	return nil
}

// refreshNames 在同一接手事务内关旧池，保留旧判定及全部证据。
func (s *Takeover) refreshNames(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	ids := make([]int64, 0, len(s.Names))
	for _, row := range s.Names {
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	q := tx.HcmPerTaskPool.Update().Where(p.TenantID(s.Docket.TenantID), p.ReviewIDIn(ids...), p.ClosedAtIsNil())
	// 未实际核过同名时，仅撤双方冲突来源，其他来源保持原代次。
	if !s.delta.recheckNames {
		q.Where(p.Or(p.ActorKeyIn(s.Owner.PersonKey, s.Next.PersonKey), p.PrincipalKeyIn(s.Owner.PersonKey, s.Next.PersonKey)))
	}
	if _, err := q.SetClosedAt(s.At).SetUpdatedAt(s.At).AddVersion(1).Save(ctx); err != nil {
		return err
	}
	if !s.delta.recheckNames {
		return nil
	}
	return s.invalidateNames(ctx, tx, cmd, ids)
}

// invalidateNames 全组有效代必须与预览相同。
func (s *Takeover) invalidateNames(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, ids []int64) error {
	n, err := tx.HcmPerReview.Update().Where(r.IDIn(ids...), r.StateNEQ("INVALID"), r.MatchEpoch(s.Docket.MatchEpoch)).
		SetState("INVALID").SetUpdatedAt(s.At).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return flow.ErrConflict
	}
	return s.recreate(ctx, tx, cmd)
}

// recreate 核对人不够时只挂起本组，不设默认处理人。
func (s *Takeover) recreate(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	state := "PENDING"
	if len(s.Reviewers) == 0 {
		state = "BLOCKED"
	}
	// 换代后保留候选对象，为每条核对记录绑定接手人。
	var updates []*ent.HcmPerReviewCreate
	for _, v := range s.Names {
		u := tx.HcmPerReview.Create().SetTenantID(v.TenantID).SetBookID(v.BookID).SetRevisionID(s.Docket.RevisionID).
			SetMemberID(int64(s.Next.MemberID)).SetBindingID(s.Next.BindingID).SetActorKey(s.Next.PersonKey).SetCommandID(cmd.ID).
			SetKind(v.Kind).SetObjectKey(v.ObjectKey).SetCandidateID(*v.CandidateID).SetMatchEpoch(s.Docket.MatchEpoch + 1).
			SetGeneration(v.Generation + 1).SetSetDigest(s.Basis).SetBasisDigest(s.Basis).SetState(state).SetNillablePhotoState(v.PhotoState)
		updates = append(updates, u)
	}
	// 没有合格核对人只登记受阻，不能下发待办。
	rows, err := tx.HcmPerReview.CreateBulk(updates...).Save(ctx)
	if err != nil || state == "BLOCKED" {
		return err
	}
	return s.issuePool(ctx, tx, rows)
}

// issuePool 先在内存为整组生成来源，再一次写入，任何一行失败整笔回滚。
func (s *Takeover) issuePool(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerReview) error {
	var pool []*ent.HcmPerTaskPoolCreate
	for _, r := range rows {
		for _, v := range s.Reviewers {
			b := tx.HcmPerTaskPool.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetReviewID(r.ID).SetGeneration(r.Generation).
				SetMemberID(int64(v.Actor.MemberID)).SetBindingID(v.Actor.BindingID).SetActorKey(v.Actor.PersonKey).SetSourceKey(v.Source).SetBasisDigest(v.Digest)
			pool = append(pool, b)
		}
	}
	return tx.HcmPerTaskPool.CreateBulk(pool...).Exec(ctx)
}

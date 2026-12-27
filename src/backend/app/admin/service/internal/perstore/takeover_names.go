// 接手后依同名完整组撤销旧资格，新组保留候选与照片状态，结论全部重新核对。
package perstore

import (
	"context"
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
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

// ReadNames 批量读取本代存量候选，未决结论不作为有效核验依据。
func (s *Takeover) ReadNames(ctx context.Context, tx *ent.Tx) error {
	d := s.Docket
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.RevisionID(d.RevisionID),
		r.Kind("NAME"), r.StateNEQ("INVALID")).Order(ent.Asc(r.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		if v.MatchEpoch == nil || *v.MatchEpoch != d.MatchEpoch || v.SetDigest == nil || v.CandidateID == nil || v.Generation == math.MaxInt32 || *v.SetDigest != *rows[0].SetDigest {
			return flow.ErrConflict
		}
	}
	s.Names = rows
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
		u := tx.HcmPerReview.Create().SetTenantID(v.TenantID).SetBookID(v.BookID).SetRevisionID(v.RevisionID).
			SetMemberID(int64(s.Next.MemberID)).SetBindingID(s.Next.BindingID).SetActorKey(s.Next.PersonKey).SetCommandID(cmd.ID).
			SetKind(v.Kind).SetObjectKey(v.ObjectKey).SetCandidateID(*v.CandidateID).SetMatchEpoch(s.Docket.MatchEpoch + 1).
			SetGeneration(v.Generation + 1).SetSetDigest(s.NameDigest).SetBasisDigest(s.Docket.BasisDigest).SetState(state).SetNillablePhotoState(v.PhotoState)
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

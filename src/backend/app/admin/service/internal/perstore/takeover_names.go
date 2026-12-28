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
		r.Kind("NAME")).Order(ent.Asc(r.FieldCandidateID, r.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	// 当前有效行和最新候选都按人员编号排序，不能用任务创建顺序比对。
	if err = s.nameGroup(rows); err != nil {
		return err
	}
	// 本人填写变更身份只升代，不派核对任务；没有出现过任务就不要求空组证据。
	if len(s.Names) == 0 && len(rows) != 0 {
		return s.emptyNames(ctx, tx, ids)
	}
	return nil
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
	return nil
}

// refreshNames 在同一接手事务内关旧池，保留旧判定及全部证据。
func (s *Takeover) refreshNames(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	ids := make([]int64, 0, len(s.Names))
	for _, row := range s.Names {
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		if s.delta.recheckNames && s.fresh != nil {
			return s.recreate(ctx, tx, cmd)
		}
		return nil
	}
	if err := s.closeNamePool(ctx, tx, ids); err != nil || !s.delta.recheckNames {
		return err
	}
	return s.invalidateNames(ctx, tx, cmd, ids)
}

// closeNamePool 在旧代失效和新代派发之前撤销冲突来源。
func (s *Takeover) closeNamePool(ctx context.Context, tx *ent.Tx, ids []int64) error {
	q := tx.HcmPerTaskPool.Update().Where(p.TenantID(s.Docket.TenantID), p.ReviewIDIn(ids...), p.ClosedAtIsNil())
	// 未实际核过同名时，仅撤双方冲突来源，其他来源保持原代次。
	if !s.delta.recheckNames {
		q.Where(p.Or(p.ActorKeyIn(s.Owner.PersonKey, s.Next.PersonKey), p.PrincipalKeyIn(s.Owner.PersonKey, s.Next.PersonKey)))
	}
	return q.SetClosedAt(s.At).SetUpdatedAt(s.At).AddVersion(1).Exec(ctx)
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

// recreate 旧记录只用于失效和回避。换版后的空组不派空任务。
func (s *Takeover) recreate(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) error {
	stop, err := s.saveFreshSet(ctx, tx, cmd)
	if err != nil || stop {
		return err
	}
	rows, state, err := s.createNameRows(ctx, tx, cmd)
	if err != nil {
		return err
	}
	return s.attachNameRows(ctx, tx, nameRowAttach{cmd: cmd, rows: rows, state: state})
}

// saveFreshSet 写新依据并判断是否为空组，空组只留依据。
func (s *Takeover) saveFreshSet(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) (bool, error) {
	if s.fresh == nil {
		return false, nil
	}
	if err := s.saveNameSet(ctx, tx, cmd); err != nil {
		return false, err
	}
	return len(s.fresh.Members) == 0, nil
}

// nameRowAttach 新代核对行落库后的复制和派发输入。
type nameRowAttach struct {
	cmd   *ent.HcmCommand     // 当前命令
	rows  []*ent.HcmPerReview // 新代核对行
	state string              // 当前组状态
}

// attachNameRows 复制旧件并按挂起或派发状态结算任务池。
func (s *Takeover) attachNameRows(ctx context.Context, tx *ent.Tx, in nameRowAttach) error {
	// 新代原件仍按本任务独立复制，旧件不跨任务开放。
	if s.NameCopies != nil {
		if err := s.NameCopies(ctx, tx, in.cmd, in.rows); err != nil {
			return err
		}
	}
	if in.state == "BLOCKED" {
		return nil
	}
	return s.issuePool(ctx, tx, in.rows)
}

// createNameRows 按核对人是否齐备决定挂起或派发，再批量写新代行。
func (s *Takeover) createNameRows(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand) ([]*ent.HcmPerReview, string, error) {
	state := "PENDING"
	if len(s.Reviewers) == 0 {
		state = "BLOCKED"
	}
	// 核对人不够时只挂起本组，不设默认处理人。
	rows, err := tx.HcmPerReview.CreateBulk(s.nameCreates(tx, cmd, state)...).Save(ctx)
	return rows, state, err
}

// nameCreates 新稿按最新原件派发，原修订仍使用该修订的有效组。
func (s *Takeover) nameCreates(tx *ent.Tx, cmd *ent.HcmCommand, state string) []*ent.HcmPerReviewCreate {
	var updates []*ent.HcmPerReviewCreate
	d := s.Docket
	if s.fresh != nil {
		for _, m := range s.fresh.Members {
			u := tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
				SetMemberID(int64(s.Next.MemberID)).SetBindingID(s.Next.BindingID).SetActorKey(s.Next.PersonKey).SetCommandID(cmd.ID).
				SetKind("NAME").SetObjectKey(m.Number).SetCandidateID(m.ID).SetMatchEpoch(d.MatchEpoch + 1).
				SetGeneration(int32(d.MatchEpoch + 1)).SetSetDigest(s.NameDigest).SetBasisDigest(d.BasisDigest).SetState(state)
			updates = append(updates, u)
		}
		return updates
	}
	// 未换稿时沿用原代的候选和照片状态。
	for _, v := range s.Names {
		u := tx.HcmPerReview.Create().SetTenantID(v.TenantID).SetBookID(v.BookID).SetRevisionID(s.Docket.RevisionID).
			SetMemberID(int64(s.Next.MemberID)).SetBindingID(s.Next.BindingID).SetActorKey(s.Next.PersonKey).SetCommandID(cmd.ID).
			SetKind(v.Kind).SetObjectKey(v.ObjectKey).SetCandidateID(*v.CandidateID).SetMatchEpoch(s.Docket.MatchEpoch + 1).
			SetGeneration(v.Generation + 1).SetSetDigest(s.NameDigest).SetBasisDigest(s.Docket.BasisDigest).SetState(state).SetNillablePhotoState(v.PhotoState)
		updates = append(updates, u)
	}
	return updates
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

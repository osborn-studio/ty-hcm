// 逐候选提交同名核实。证据落库、抢占、关闭待办须由上层在同一事务中完成。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// NameCommand 整组及核实来源须在持锁事务中重新计算。
type NameCommand struct {
	ProofFor   NameProofCheck        `json:"-"` // 0021 对同一候选的核实
	Set        perstore.CandidateSet // 当前全集
	Check      perstore.NameCheck    // 经权限和逐人证据核实后的意见
	Review     int64                 // 原核查号
	Expected   int64                 // 核查版本
	Generation int32                 // 待办代次
	Command    int64                 // 本次核查命令
	At         time.Time             // 服务时刻
}

// RecordName 对齐原修订和组代，仅未处理的当前待办可以提交。
func RecordName(ctx context.Context, tx *ent.Tx, in NameCommand) error {
	s, k, g := in.Set, in.Check, in.Check.Grant
	if tx == nil || in.Review <= 0 || in.Expected <= 0 || in.Generation <= 0 || in.Command <= 0 || in.At.IsZero() || !digestOK(s.Basis) {
		return roles.ErrInvalid
	}
	verdict := s.Check(k)
	if verdict != k.Verdict || (verdict != "SAME" && verdict != "DIFFERENT" && !in.supplement()) {
		return roles.ErrConflict
	}
	// 同一核对人办理别的修订时留下的依据也不能借用。
	proof := reviewProofScope{tenant: s.Tenant, book: s.Book, revision: s.Revision, member: g.Member, binding: g.Binding, actor: g.Actor, principal: g.Principal}
	if err := proof.verifyName(ctx, tx, in); err != nil {
		return err
	}
	u := tx.HcmPerReview.Update().Where(r.TenantID(s.Tenant), r.BookID(s.Book), r.RevisionID(s.Revision),
		r.ID(in.Review), r.Version(in.Expected), r.Generation(in.Generation), r.Kind("NAME"), r.State("PENDING"),
		r.MatchEpoch(s.Epoch), r.CandidateID(k.Candidate), r.SetDigest(k.Set), r.BasisDigest(s.Basis),
		r.DecidedAtIsNil(), r.CheckActorKeyIsNil())
	return in.claim(ctx, u)
}

// claim 数据库再排除原经办和代理，同人须回经办核证，不能作异人通过。
func (in NameCommand) claim(ctx context.Context, u *ent.HcmPerReviewUpdate) error {
	k, g := in.Check, in.Check.Grant
	keys := []string{g.Actor}
	if g.Principal != "" {
		keys = append(keys, g.Principal)
		u.SetCheckPrincipalKey(g.Principal)
	}
	state := "PASSED" // 同人意见退回经办，禁止按异人通过。
	if k.Verdict != "DIFFERENT" {
		state = "RETURNED"
	}
	u.Where(r.ActorKeyNotIn(keys...), r.Or(r.PrincipalKeyIsNil(), r.PrincipalKeyNotIn(keys...))).
		SetCheckMemberID(g.Member).SetCheckBindingID(g.Binding).SetCheckActorKey(g.Actor).SetCheckCommandID(in.Command).
		SetProofID(k.Proof).SetReasonRef(k.Reason).SetSourceKey(k.Source).SetVerdict(k.Verdict).SetState(state)
	n, err := u.SetDecidedAt(in.At).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// ExpireNameReviews 按冻结旧组逐项核销，返回须在本事务关闭的旧池、核看链接所对应的核查号。
func ExpireNameReviews(ctx context.Context, tx *ent.Tx, old perstore.CandidateSet) ([]int64, error) {
	digest := old.Digest()
	if tx == nil || digest == "" || len(old.Rows) == 0 {
		return nil, roles.ErrInvalid
	}
	people := make([]int64, 0, len(old.Rows))
	for _, row := range old.Rows {
		people = append(people, row.ID)
	}
	ids, err := tx.HcmPerReview.Query().Where(r.TenantID(old.Tenant), r.BookID(old.Book), r.RevisionID(old.Revision), // 按组代及摘要锁住全部原核查行。
		r.Kind("NAME"), r.MatchEpoch(old.Epoch), r.SetDigest(digest), r.CandidateIDIn(people...), r.StateNEQ("INVALID")).
		Order(ent.Asc(r.FieldID)).ForUpdate().IDs(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) != len(people) {
		return nil, roles.ErrConflict
	}
	return ids, invalidateReviews(ctx, tx, old, ids)
}

// invalidateReviews 保留原意见、参与人和证明，不重开旧任务。
func invalidateReviews(ctx context.Context, tx *ent.Tx, old perstore.CandidateSet, ids []int64) error {
	n, err := tx.HcmPerReview.Update().Where(r.TenantID(old.Tenant), r.BookID(old.Book), r.IDIn(ids...)).
		SetState("INVALID").AddVersion(1).Save(ctx)
	if err == nil && n != len(ids) {
		return roles.ErrConflict
	}
	return err
}

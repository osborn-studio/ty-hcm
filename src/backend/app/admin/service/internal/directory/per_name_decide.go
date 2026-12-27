// 被派到的 HR 在本人任务内看完原件后交当面核对结论，整组按派发或接手留下的记录值复核。
package directory

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DecideNameTask 结论、来源、候选和原件核看必须在同一事务内重验。
func (w Workflow) DecideNameTask(ctx context.Context, in *api.NameDecision) (*api.NameDecisionReply, error) {
	if !validNameDecision(in) {
		return nil, roles.ErrInvalid
	}
	var out *api.NameDecisionReply
	err := w.run(ctx, false, true, func(x *workSession) error {
		if x.me == nil || in.GetReviewId() <= 0 {
			return roles.ErrForbidden
		}
		pools, err := x.namePools(in.GetReviewId())
		if err != nil || len(pools) == 0 {
			return roles.ErrForbidden
		}
		p := pools[0]
		if p.Generation != in.GetGeneration() {
			return roles.ErrConflict
		}
		r, err := x.Tx.HcmPerReview.Get(ctx, *p.ReviewID)
		if err != nil || r.State != "PENDING" || r.Version != in.GetExpected() || r.SetDigest == nil {
			return roles.ErrConflict
		}
		q, cand, oa, err := x.nameReviewFor(p, in.GetCandidateId())
		if err != nil {
			return err
		}
		req := x.request("PER_NAME_CHECK", in.GetRequestId(), fmt.Sprintf("review:%d", r.ID), in)
		cmd, err := x.record(req, fmt.Sprint(r.ID), "COMPLETED")
		if err != nil {
			return err
		}
		reason, err := perstore.RecordReason(x.ctx, x.Tx, cmd, in.GetReason())
		if err != nil {
			return err
		}
		grant := per.ProfileGrant{Action: "checkName", Actor: p.ActorKey, Member: p.MemberID, Binding: p.BindingID, Works: cand.Works, Authority: p.SourceKey}
		photo, err := data.NamePhotoProofFor(ctx, x.Tx, q.Command.Set, cand.ID)
		if err != nil {
			return err
		}
		q.Command.Command = cmd.ID
		q.Command.Check = perstore.NameCheck{Candidate: cand.ID, Version: cand.Version, Set: *r.SetDigest, Grant: grant,
			Bound: p.BindingID, Source: p.SourceKey, Verdict: in.GetVerdict(), Reason: reason, NewID: true, Allowed: true,
			MissingProof: photo.MissingProof, Marker: photo.Marker, Register: photo.Register, History: photo.History}
		orig := oa.NameViews(q)
		proof, err := orig.Stamp(ctx, x.Tx)
		if err != nil {
			return err
		}
		q = orig.Bind()
		q.Command.Check.Proof = proof
		if err = q.Record(ctx, x.Tx); err != nil {
			return err
		}
		t, err := x.nameTask(p)
		out = &api.NameDecisionReply{Task: t}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// validNameDecision 外部只提交意见、受控说明和本次定位，说明最长沿用平台五百字限制。
func validNameDecision(in *api.NameDecision) bool {
	if in == nil || in.GetCandidateId() <= 0 || in.GetReviewId() <= 0 || in.GetExpected() <= 0 || in.GetGeneration() <= 0 || !validKey(in.GetRequestId()) {
		return false
	}
	reason := in.GetReason()
	return (in.GetVerdict() == "SAME" || in.GetVerdict() == "DIFFERENT") && reason != "" && strings.TrimSpace(reason) == reason &&
		!strings.ContainsRune(reason, 0) && utf8.RuneCountInString(reason) <= 500
}

// nameReviewFor 按核对行来源重建组，首次派发和接手都走来源适配器，不另造摘要。
func (x *workSession) nameReviewFor(p *ent.HcmPerTaskPool, candidate int64) (NameReview, perstore.Candidate, OriginalAccess, error) {
	r, err := x.Tx.HcmPerReview.Get(x.ctx, *p.ReviewID)
	if err != nil || r.Kind != "NAME" || r.State != "PENDING" || r.SetDigest == nil || r.MatchEpoch == nil {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, roles.ErrConflict
	}
	src, d, err := data.NameSourceForReview(x.ctx, x.Tx.Client(), r)
	if err != nil || d == nil {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, roles.ErrConflict
	}
	oa, ok := x.approvalViews.(OriginalAccess)
	if !ok || oa.Store.Keys == nil {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, roles.ErrForbidden
	}
	in := data.NameSourceInput{Review: r, Docket: d, Store: oa.Store, At: x.Now}
	query, err := src.Query(x.ctx, x.Tx, in)
	if err != nil {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, err
	}
	built, err := src.Candidates(x.ctx, x.Tx, in, query)
	if err != nil {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, err
	}
	cand, err := x.projectNameRows(r, built, candidate)
	if err != nil {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, err
	}
	if built.Digest() != *r.SetDigest {
		return NameReview{}, perstore.Candidate{}, OriginalAccess{}, roles.ErrConflict
	}
	grant := per.ProfileGrant{Action: "checkName", Actor: p.ActorKey, Member: p.MemberID, Binding: p.BindingID, Works: cand.Works, Authority: p.SourceKey}
	check := perstore.NameCheck{Candidate: cand.ID, Version: cand.Version, Set: *r.SetDigest, Bound: p.BindingID, Source: p.SourceKey, Grant: grant}
	return NameReview{Query: query, Operator: data.EntryOperator{Actor: x.Actor, Binding: p.BindingID, Person: p.ActorKey, At: x.Now},
		Source:  data.ReviewSource{Pool: p.ID, Version: p.Version, Key: p.SourceKey, Basis: p.BasisDigest},
		Command: data.NameCommand{Set: built, Check: check, Review: r.ID, Expected: r.Version, Generation: r.Generation, At: x.Now}}, cand, oa, nil
}

// projectNameRows 冻结身份全集不变，仅按本代核对行恢复服务端可见性和照片状态。
func (x *workSession) projectNameRows(r *ent.HcmPerReview, built perstore.CandidateSet, candidate int64) (perstore.Candidate, error) {
	rows, err := x.Tx.HcmPerReview.Query().Where(review.TenantID(r.TenantID), review.BookID(r.BookID), review.RevisionID(r.RevisionID),
		review.Kind("NAME"), review.SetDigest(*r.SetDigest), review.MatchEpoch(*r.MatchEpoch), review.StateNEQ("INVALID")).All(x.ctx)
	if err != nil {
		return perstore.Candidate{}, err
	}
	photos := map[int64]string{}
	for _, row := range rows {
		if row.CandidateID != nil && row.PhotoState != nil {
			photos[*row.CandidateID] = *row.PhotoState
		}
	}
	var out perstore.Candidate
	for i := range built.Rows {
		built.Rows[i].Visible = true
		built.Rows[i].Photo = photos[built.Rows[i].ID]
		if built.Rows[i].ID == candidate {
			out = built.Rows[i]
		}
	}
	if out.ID == 0 {
		return out, roles.ErrConflict
	}
	return out, nil
}

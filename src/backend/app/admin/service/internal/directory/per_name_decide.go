// 被派到的 HR 在本人任务内看完原件后交当面核对结论，整组摘要须与派发一致。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DecideNameTask 结论、来源、候选和原件核看必须在同一事务内重验。
func (w Workflow) DecideNameTask(ctx context.Context, in *api.NameDecision) (*api.NameDecisionReply, error) {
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
		d, err := x.Tx.HcmPerDocket.Query().Where(docket.TenantID(r.TenantID), docket.BookID(r.BookID), docket.RevisionID(r.RevisionID), docket.Kind("ENTRY")).Only(ctx)
		if err != nil {
			return err
		}
		oa, ok := x.approvalViews.(OriginalAccess)
		if !ok || oa.Store.Keys == nil {
			return roles.ErrForbidden
		}
		query, err := oa.Store.EntryIdentifier(ctx, x.Tx, d)
		if err != nil {
			return err
		}
		cands, err := data.LockCandidates(ctx, x.Tx, query)
		if err != nil {
			return err
		}
		set, err := oa.Store.FirstNameSet(ctx, x.Tx, d, cands, x.Now)
		if err != nil || set.Digest() == "" || set.Digest() != *r.SetDigest {
			return roles.ErrConflict
		}
		var cand perstore.Candidate
		for _, v := range cands {
			if v.ID == in.GetCandidateId() {
				cand = v
			}
		}
		if cand.ID == 0 {
			return roles.ErrConflict
		}
		req := x.request("PER_NAME_CHECK", in.GetRequestId(), fmt.Sprintf("review:%d", r.ID), in)
		cmd, err := x.record(req, fmt.Sprint(r.ID), "COMPLETED")
		if err != nil {
			return err
		}
		grant := per.ProfileGrant{Action: "checkName", Actor: p.ActorKey, Member: p.MemberID, Binding: p.BindingID, Works: cand.Works, Authority: p.SourceKey}
		q := NameReview{
			Query:    query,
			Operator: data.EntryOperator{Actor: x.Actor, Binding: p.BindingID, Person: p.ActorKey, At: x.Now},
			Source:   data.ReviewSource{Pool: p.ID, Version: p.Version, Key: p.SourceKey, Basis: p.BasisDigest},
			Command: data.NameCommand{Set: set, Review: r.ID, Expected: r.Version, Generation: r.Generation, At: x.Now, Command: cmd.ID,
				Check: perstore.NameCheck{Candidate: cand.ID, Version: cand.Version, Set: set.Digest(), Grant: grant, Bound: p.BindingID,
					Source: p.SourceKey, Verdict: in.GetVerdict(), NewID: true, Allowed: true}},
		}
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

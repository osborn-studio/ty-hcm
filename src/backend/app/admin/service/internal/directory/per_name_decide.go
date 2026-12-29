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

// nameReviewResult 一次同名核对所需的重建组、候选和原件访问。
type nameReviewResult struct {
	Docket    *ent.HcmPerDocket  // 已重建来源的当版原单
	Review    NameReview         // 核对命令
	Candidate perstore.Candidate // 当前候选
	Originals OriginalAccess     // 公共原件访问
}

// DecideNameTask 结论、来源、候选和原件核看必须在同一事务内重验。
func (w Workflow) DecideNameTask(ctx context.Context, in *api.NameDecision) (*api.NameDecisionReply, error) {
	if !validNameDecision(in) {
		return nil, roles.ErrInvalid
	}
	var out *api.NameDecisionReply
	err := w.run(ctx, false, true, func(x *workSession) error {
		// 结论写入和任务回读必须在同一事务锁内完成。
		t, err := x.decideName(in)
		if err != nil {
			return err
		}
		out = &api.NameDecisionReply{Task: t}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// decideName 当前到期池行下记录结论、核看证据并回读任务。
func (x *workSession) decideName(in *api.NameDecision) (*api.NameTask, error) {
	p, r, err := x.nameDecisionTask(in)
	if err != nil {
		return nil, err
	}
	// 来源、候选和原件访问都在同一事务内按当前池行重建。
	res, err := x.nameReviewFor(p, in.GetCandidateId())
	if err != nil {
		return nil, err
	}
	if err = x.recordNameDecision(p, r, res, in); err != nil {
		return nil, err
	}
	return x.nameTask(p)
}

// nameDecisionTask 只接受当前核对人的待办池行和未处理核对行。
func (x *workSession) nameDecisionTask(in *api.NameDecision) (*ent.HcmPerTaskPool, *ent.HcmPerReview, error) {
	if x.me == nil || in.GetReviewId() <= 0 {
		return nil, nil, roles.ErrForbidden
	}
	pools, err := x.namePools(in.GetReviewId())
	if err != nil || len(pools) == 0 {
		return nil, nil, roles.ErrForbidden
	}
	p := pools[0]
	// 代次和版本都必须对应当前任务，不能用旧暂存页提交。
	if p.Generation != in.GetGeneration() {
		return nil, nil, roles.ErrConflict
	}
	r, err := x.Tx.HcmPerReview.Get(x.ctx, *p.ReviewID)
	if err != nil || r.State != "PENDING" || r.Version != in.GetExpected() || r.SetDigest == nil {
		return nil, nil, roles.ErrConflict
	}
	return p, r, nil
}

// recordNameDecision 写命令、原因和核看证据，再按服务端事实复核结论。
func (x *workSession) recordNameDecision(p *ent.HcmPerTaskPool, r *ent.HcmPerReview, res nameReviewResult, in *api.NameDecision) error {
	req := x.request("PER_NAME_CHECK", in.GetRequestId(), fmt.Sprintf("review:%d", r.ID), in)
	cmd, err := x.record(req, fmt.Sprint(r.ID), "COMPLETED")
	if err != nil {
		return err
	}
	reason, err := perstore.RecordReason(x.ctx, x.Tx, cmd, in.GetReason())
	if err != nil {
		return err
	}
	// 缺件核实标志只由当前资料事实重算，页面不能自行声明。
	photo, err := data.NamePhotoProofFor(x.ctx, x.Tx, data.NamePhotoGroup{Set: res.Review.Command.Set, Query: res.Review.Query, At: x.Now}, res.Candidate.ID)
	if err != nil {
		return err
	}
	res.Review.Command.Command = cmd.ID
	res.Review.Command.Check = nameDecisionCheck(nameDecisionProof{p: p, r: r, cand: res.Candidate, in: in, reason: reason, photo: photo})
	return x.stampNameDecision(res)
}

// stampNameDecision 把核看证明回到原命令，再复核并记录结论。
func (x *workSession) stampNameDecision(res nameReviewResult) error {
	orig := res.Originals.NameViews(res.Review)
	proof, err := orig.Stamp(x.ctx, x.Tx)
	if err != nil {
		return err
	}
	// 核看证明回到原命令后，再补齐意见和证据号。
	res.Review = orig.Bind()
	res.Review.Command.Check.Proof = proof
	return res.Review.Record(x.ctx, x.Tx)
}

// nameDecisionProof 结论核验共用的池行、核对行、候选和意见事实。
type nameDecisionProof struct {
	p      *ent.HcmPerTaskPool // 当前任务池
	r      *ent.HcmPerReview   // 当前核对行
	cand   perstore.Candidate  // 当前候选
	in     *api.NameDecision   // 核对意见
	reason int64               // 受控原因引用
	photo  data.NamePhotoProof // 服务端重算的缺件依据
}

// nameDecisionCheck 核对人意见绑定当前候选、整组摘要和来源授权。
func nameDecisionCheck(in nameDecisionProof) perstore.NameCheck {
	grant := per.ProfileGrant{Action: "checkName", Actor: in.p.ActorKey, Member: in.p.MemberID, Binding: in.p.BindingID, Works: in.cand.CheckWorks(), Authority: in.p.SourceKey}
	return perstore.NameCheck{Candidate: in.cand.ID, Version: in.cand.Version, Set: *in.r.SetDigest, Grant: grant,
		Bound: in.p.BindingID, Source: in.p.SourceKey, Verdict: in.in.GetVerdict(), Reason: in.reason, NewID: true, Allowed: true,
		MissingProof: in.photo.MissingProof, Marker: in.photo.Marker, Register: in.photo.Register, History: in.photo.History}
}

// validNameDecision 外部只提交意见、受控说明和本次定位，说明最长沿用平台五百字限制。
func validNameDecision(in *api.NameDecision) bool {
	if in == nil || in.GetCandidateId() <= 0 || in.GetReviewId() <= 0 || in.GetExpected() <= 0 || in.GetGeneration() <= 0 || !validKey(in.GetRequestId()) {
		return false
	}
	reason := in.GetReason()
	return (in.GetVerdict() == "SAME" || in.GetVerdict() == "DIFFERENT" || in.GetVerdict() == "SUPPLEMENT") && validNameNote(reason)
}

// validNameNote 核对人和经办的说明都不能省略、超限或带空字节。
func validNameNote(reason string) bool {
	return reason != "" && strings.TrimSpace(reason) == reason &&
		!strings.ContainsRune(reason, 0) && utf8.RuneCountInString(reason) <= 500
}

// nameSourceBinding 一个核对行对应的已注册来源原单及公共原件访问。
type nameSourceBinding struct {
	Source data.NameSource   // 来源适配器
	Docket *ent.HcmPerDocket // 来源原单
	Access OriginalAccess    // 公共原件访问
}

// nameReviewFor 按核对行来源重建组，首次派发和接手都走来源适配器，不另造摘要。
func (x *workSession) nameReviewFor(p *ent.HcmPerTaskPool, candidate int64) (nameReviewResult, error) {
	r, err := x.pendingNameReview(p)
	if err != nil {
		return nameReviewResult{}, err
	}
	bind, err := x.nameSourceBinding(r)
	if err != nil {
		return nameReviewResult{}, err
	}
	return x.rebuildNameReview(bind, p, r, candidate)
}

// rebuildNameReview 来源查询和候选重建在同一事务与同一企业锁内完成。
func (x *workSession) rebuildNameReview(bind nameSourceBinding, p *ent.HcmPerTaskPool, r *ent.HcmPerReview, candidate int64) (nameReviewResult, error) {
	query, built, err := x.loadNameGroup(bind, r)
	if err != nil {
		return nameReviewResult{}, err
	}
	cand, err := x.projectNameRows(r, built, candidate)
	if err != nil {
		return nameReviewResult{}, err
	}
	if built.Digest() != *r.SetDigest {
		return nameReviewResult{}, roles.ErrConflict
	}
	// 核准整组后只计算当前一人的明细。
	if err = x.namePeriods(&cand, built); err != nil {
		return nameReviewResult{}, err
	}
	return x.buildNameReview(nameReviewBuild{p: p, r: r, bind: bind, query: query, built: built, cand: cand}), nil
}

// loadNameGroup 在同一事务内按来源重建查询条件和候选全集。
func (x *workSession) loadNameGroup(bind nameSourceBinding, r *ent.HcmPerReview) (data.CandidateQuery, perstore.CandidateSet, error) {
	in := data.NameSourceInput{Review: r, Docket: bind.Docket, Store: bind.Access.Store, At: x.Now}
	query, err := bind.Source.Query(x.ctx, x.Tx, in)
	if err != nil {
		return data.CandidateQuery{}, perstore.CandidateSet{}, err
	}
	built, err := bind.Source.Candidates(x.ctx, x.Tx, in, query)
	if err != nil {
		return data.CandidateQuery{}, perstore.CandidateSet{}, err
	}
	return query, built, nil
}

// nameReviewBuild 一次核对命令装配所需的来源、组、候选和定位。
type nameReviewBuild struct {
	p     *ent.HcmPerTaskPool   // 当前任务池
	r     *ent.HcmPerReview     // 当前核对行
	bind  nameSourceBinding     // 来源原单与原件访问
	query data.CandidateQuery   // 来源查重条件
	built perstore.CandidateSet // 重建后的整组
	cand  perstore.Candidate    // 当前候选
}

// pendingNameReview 核对行必须仍待处理且带当前组摘要和代次。
func (x *workSession) pendingNameReview(p *ent.HcmPerTaskPool) (*ent.HcmPerReview, error) {
	r, err := x.Tx.HcmPerReview.Get(x.ctx, *p.ReviewID)
	if err != nil || r.Kind != "NAME" || r.State != "PENDING" || r.SetDigest == nil || r.MatchEpoch == nil {
		return nil, roles.ErrConflict
	}
	return r, nil
}

// nameSourceBinding 校验公共原件存储并定位唯一来源原单。
func (x *workSession) nameSourceBinding(r *ent.HcmPerReview) (nameSourceBinding, error) {
	src, d, err := data.NameSourceForReview(x.ctx, x.Tx.Client(), r)
	if err != nil || d == nil {
		return nameSourceBinding{}, roles.ErrConflict
	}
	oa, ok := x.approvalViews.(OriginalAccess)
	if !ok || oa.Store.Keys == nil {
		return nameSourceBinding{}, roles.ErrForbidden
	}
	return nameSourceBinding{Source: src, Docket: d, Access: oa}, nil
}

// buildNameReview 把已重建组、候选、原件访问和操作人装配成核对命令。
func (x *workSession) buildNameReview(in nameReviewBuild) nameReviewResult {
	// 授权范围仍取当前池行和候选工作，不接收页面值。
	grant := per.ProfileGrant{Action: "checkName", Actor: in.p.ActorKey, Member: in.p.MemberID, Binding: in.p.BindingID, Works: in.cand.CheckWorks(), Authority: in.p.SourceKey}
	check := perstore.NameCheck{Candidate: in.cand.ID, Version: in.cand.Version, Set: *in.r.SetDigest, Bound: in.p.BindingID, Source: in.p.SourceKey, Grant: grant}
	return nameReviewResult{
		Review: NameReview{Query: in.query, Operator: data.EntryOperator{Actor: x.Actor, Binding: in.p.BindingID, Person: in.p.ActorKey, At: x.Now},
			Source:  data.ReviewSource{Pool: in.p.ID, Version: in.p.Version, Key: in.p.SourceKey, Basis: in.p.BasisDigest},
			Command: data.NameCommand{Set: in.built, Check: check, Review: in.r.ID, Expected: in.r.Version, Generation: in.r.Generation, At: x.Now}},
		Candidate: in.cand, Docket: in.bind.Docket,
		Originals: in.bind.Access,
	}
}

// projectNameRows 冻结身份全集不变，仅按本代核对行恢复服务端可见性和照片状态。
func (x *workSession) projectNameRows(r *ent.HcmPerReview, built perstore.CandidateSet, candidate int64) (perstore.Candidate, error) {
	rows, err := x.Tx.HcmPerReview.Query().Where(review.TenantID(r.TenantID), review.BookID(r.BookID), review.RevisionID(r.RevisionID),
		review.Kind("NAME"), review.SetDigest(*r.SetDigest), review.MatchEpoch(*r.MatchEpoch), review.StateNEQ("INVALID")).All(x.ctx)
	if err != nil {
		return perstore.Candidate{}, err
	}
	// 照片状态只取同组当前行，不能由页面带入候选可见性。
	photos := map[int64]string{}
	for _, row := range rows {
		if row.CandidateID != nil && row.PhotoState != nil {
			photos[*row.CandidateID] = *row.PhotoState
		}
	}
	return applyNamePhotos(built, photos, candidate)
}

// applyNamePhotos 按同组行恢复全体可见和当前候选照片状态。
func applyNamePhotos(built perstore.CandidateSet, photos map[int64]string, candidate int64) (perstore.Candidate, error) {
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

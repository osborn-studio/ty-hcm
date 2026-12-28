// 被派到的 HR 只读取本人任务池内的同名候选，不回传证件或照片内容。
package directory

import (
	"context"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ListNameTasks 仅列当前账号未关闭的待核任务，版本和代次随行返回。
func (w Workflow) ListNameTasks(ctx context.Context, q *api.NameTaskQuery) (*api.NameTaskPage, error) {
	var out *api.NameTaskPage
	err := w.run(ctx, false, false, func(x *workSession) error {
		rows, err := x.namePools(q.GetReviewId())
		if err != nil {
			return err
		}
		// 每行只投影本人任务池可读字段，不返回证件内容。
		out, err = x.nameTaskPage(rows)
		return err
	})
	return out, err
}

// nameTaskPage 逐行回读任务，缺详情时整页失败而不是静默遗漏。
func (x *workSession) nameTaskPage(rows []*ent.HcmPerTaskPool) (*api.NameTaskPage, error) {
	page := &api.NameTaskPage{}
	for _, row := range rows {
		t, err := x.nameTask(row)
		if err != nil {
			return nil, err
		}
		if t != nil {
			page.Items = append(page.Items, t)
		}
	}
	return page, nil
}

// GetNameTask 只允许本人任务池内的任务，不能按编号越权读取。
func (w Workflow) GetNameTask(ctx context.Context, q *api.NameTaskQuery) (*api.NameTask, error) {
	var out *api.NameTask
	err := w.run(ctx, false, false, func(x *workSession) error {
		var err error
		out, err = x.getNameTask(q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// getNameTask 校验编号并只读取本人未关闭池行，再补充本任务原件清单。
func (x *workSession) getNameTask(q *api.NameTaskQuery) (*api.NameTask, error) {
	if q.GetReviewId() <= 0 {
		return nil, roles.ErrInvalid
	}
	rows, err := x.namePools(q.GetReviewId())
	if err != nil {
		return nil, err
	}
	// 只能读取本人未关闭任务池，找不到按无权处理。
	if len(rows) == 0 {
		return nil, roles.ErrForbidden
	}
	out, err := x.nameTask(rows[0])
	if err != nil || out == nil {
		return nil, err
	}
	if err = x.nameTaskFiles(rows[0], out); err != nil {
		return nil, err
	}
	return out, nil
}

// NameReviewFor 核看前按任务池归属重建组，不接收页面传入的候选集。
func (w Workflow) NameReviewFor(ctx context.Context, reviewID, candidate int64) (NameReview, error) {
	var out NameReview
	err := w.run(ctx, false, false, func(x *workSession) error {
		pools, err := x.namePools(reviewID)
		if err != nil {
			return err
		}
		if len(pools) == 0 {
			return roles.ErrForbidden
		}
		res, err := x.nameReviewFor(pools[0], candidate)
		out = res.Review
		return err
	})
	return out, err
}

// namePools 同一账号可能被派到同一任务的多条来源，只按评论编号去重。
func (x *workSession) namePools(id int64) ([]*ent.HcmPerTaskPool, error) {
	a := x.Actor
	q := x.Tx.HcmPerTaskPool.Query().Where(pool.TenantID(int64(a.TenantID)), pool.BookID(a.BookID),
		pool.MemberID(int64(a.MembershipID)), pool.ClosedAtIsNil())
	if id > 0 {
		q.Where(pool.ReviewID(id))
	}
	return q.Order(ent.Asc(pool.FieldReviewID, pool.FieldID)).All(x.ctx)
}

// nameTask 回读整组候选和当前结论，只暴露必要识别项。
func (x *workSession) nameTask(p *ent.HcmPerTaskPool) (*api.NameTask, error) {
	if p.ReviewID == nil {
		return nil, nil
	}
	r, err := x.Tx.HcmPerReview.Get(x.ctx, *p.ReviewID)
	if err != nil || r.Kind != "NAME" || r.SetDigest == nil {
		return nil, err
	}
	// 来源原单决定返回哪个原单，缺失即不能假定是入职单。
	_, d, err := data.NameSourceForReview(x.ctx, x.Tx.Client(), r)
	if err != nil || d == nil {
		return nil, roles.ErrConflict
	}
	group, err := x.nameGroupRows(r)
	if err != nil {
		return nil, err
	}
	out := newNameTask(r, d)
	if r.CandidateID == nil {
		return out, nil
	}
	return out, x.fillNameCandidates(out, r, group)
}

// nameGroupRows 取当前代仍有效的整组候选行。
func (x *workSession) nameGroupRows(r *ent.HcmPerReview) ([]*ent.HcmPerReview, error) {
	return x.Tx.HcmPerReview.Query().Where(review.TenantID(r.TenantID), review.BookID(r.BookID), review.RevisionID(r.RevisionID),
		review.Kind("NAME"), review.SetDigest(*r.SetDigest), review.StateNEQ("INVALID")).Order(ent.Asc(review.FieldCandidateID)).All(x.ctx)
}

// newNameTask 只暴露任务定位、当前代次、状态和候选编号。
func newNameTask(r *ent.HcmPerReview, d *ent.HcmPerDocket) *api.NameTask {
	return &api.NameTask{ReviewId: r.ID, CaseId: d.CaseID, RevisionId: r.RevisionID, Generation: r.Generation,
		State: r.State, Version: r.Version, CandidateId: derefID(r.CandidateID), Verdict: derefString(r.Verdict)}
}

// fillNameCandidates 按冻结行补候选展示名、工号和版本。
func (x *workSession) fillNameCandidates(out *api.NameTask, r *ent.HcmPerReview, group []*ent.HcmPerReview) error {
	var ids []int64
	for _, g := range group {
		if g.CandidateID != nil {
			ids = append(ids, *g.CandidateID)
		}
	}
	// 人员只按冻结候选 ID 排序读取，不能用页面传入候选。
	people, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(r.TenantID), person.IDIn(ids...)).Order(ent.Asc(person.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range people {
		out.Candidates = append(out.Candidates, &api.NameCandidate{CandidateId: v.ID, Version: v.Version, DisplayName: v.DisplayName, PersonNo: v.PersonNo})
	}
	return nil
}

// nameTaskFiles 只在详情按本任务候选复验当前代、完整权限和资料用途。
func (x *workSession) nameTaskFiles(p *ent.HcmPerTaskPool, out *api.NameTask) error {
	res, err := x.nameReviewFor(p, out.CandidateId)
	if err != nil {
		return err
	}
	packet, err := res.Originals.NameViews(res.Review).packet(x.ctx, x.Tx)
	if err != nil {
		return err
	}
	// 详情签发打开凭据，单纯取件不能替代。
	detail, err := packet.OpenDetail(x.ctx, x.Tx)
	if err != nil {
		return err
	}
	out.Originals = nameOriginalRefs(detail.Files)
	if detail.Roster != nil {
		applyRosterDetail(out, detail.Roster)
	}
	return nil
}

// nameOriginalRefs 不向页面输出密文号、保存路径和后台用途定位。
func nameOriginalRefs(files []per.Original) []*api.NameOriginalRef {
	out := make([]*api.NameOriginalRef, 0, len(files))
	for _, file := range files {
		out = append(out, &api.NameOriginalRef{AssetId: file.ID, Edition: file.Edition,
			Category: file.Category, Candidate: strings.HasPrefix(file.Scope, "name/")})
	}
	return out
}

// derefID 可空候选编号不转成其他对象。
func derefID(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// derefString 可空结论按未填写返回空串。
func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// 被派到的 HR 只读取本人任务池内的同名候选，不回传证件或照片内容。
package directory

import (
	"context"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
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
		page := &api.NameTaskPage{}
		for _, row := range rows {
			t, e := x.nameTask(row)
			if e != nil {
				return e
			}
			if t != nil {
				page.Items = append(page.Items, t)
			}
		}
		out = page
		return nil
	})
	return out, err
}

// GetNameTask 只允许本人任务池内的任务，不能按编号越权读取。
func (w Workflow) GetNameTask(ctx context.Context, q *api.NameTaskQuery) (*api.NameTask, error) {
	var out *api.NameTask
	err := w.run(ctx, false, false, func(x *workSession) error {
		if q.GetReviewId() <= 0 {
			return roles.ErrInvalid
		}
		rows, err := x.namePools(q.GetReviewId())
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return roles.ErrForbidden
		}
		out, err = x.nameTask(rows[0])
		if err != nil || out == nil {
			return err
		}
		return x.nameTaskFiles(rows[0], out)
	})
	if err != nil {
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
		out, _, _, err = x.nameReviewFor(pools[0], candidate)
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
	d, err := x.Tx.HcmPerDocket.Query().Where(docket.TenantID(r.TenantID), docket.BookID(r.BookID), docket.RevisionID(r.RevisionID), docket.Kind("ENTRY")).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	group, err := x.Tx.HcmPerReview.Query().Where(review.TenantID(r.TenantID), review.BookID(r.BookID), review.RevisionID(r.RevisionID),
		review.Kind("NAME"), review.SetDigest(*r.SetDigest), review.StateNEQ("INVALID")).Order(ent.Asc(review.FieldCandidateID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	out := &api.NameTask{ReviewId: r.ID, CaseId: d.CaseID, RevisionId: r.RevisionID, Generation: r.Generation,
		State: r.State, Version: r.Version, CandidateId: derefID(r.CandidateID), Verdict: derefString(r.Verdict)}
	if r.CandidateID == nil {
		return out, nil
	}
	var ids []int64
	for _, g := range group {
		if g.CandidateID != nil {
			ids = append(ids, *g.CandidateID)
		}
	}
	people, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(r.TenantID), person.IDIn(ids...)).Order(ent.Asc(person.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range people {
		out.Candidates = append(out.Candidates, &api.NameCandidate{CandidateId: v.ID, Version: v.Version, DisplayName: v.DisplayName, PersonNo: v.PersonNo})
	}
	return out, nil
}

// nameTaskFiles 只在详情按本任务候选复验当前代、完整权限和资料用途。
func (x *workSession) nameTaskFiles(p *ent.HcmPerTaskPool, out *api.NameTask) error {
	q, _, access, err := x.nameReviewFor(p, out.CandidateId)
	if err != nil {
		return err
	}
	files, err := access.NameViews(q).Files(x.ctx, x.Tx)
	if err != nil {
		return err
	}
	// 不向页面输出密文号、保存路径和后台用途定位。
	for _, file := range files {
		out.Originals = append(out.Originals, &api.NameOriginalRef{AssetId: file.ID, Edition: file.Edition,
			Category: file.Category, Candidate: strings.HasPrefix(file.Scope, "name/")})
	}
	return nil
}

// derefID 可空候选编号不转成其他对象。
func derefID(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

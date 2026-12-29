// 被派到的 HR 只读取本人任务池内的同名候选，不回传证件或照片内容。
package directory

import (
	"context"
	"strings"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ListNameTasks 仅列当前账号未关闭的待核任务，版本和代次随行返回。
func (w Workflow) ListNameTasks(ctx context.Context, q *api.NameTaskQuery) (*api.NameTaskPage, error) {
	if q.GetSupplementCaseId() != 0 || q.GetSupplementGroupId() != 0 {
		return w.nameSupplements(ctx, q)
	}
	var out *api.NameTaskPage
	err := w.run(ctx, false, false, func(x *workSession) error {
		rows, err := x.namePoolRows(q.GetReviewId())
		if err != nil {
			return err
		}
		// 每行只投影本人任务池可读字段，不返回证件内容。
		out, err = x.nameTaskPage(rows)
		return err
	})
	return out, err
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
	if q.GetReviewId() <= 0 || q.GetSupplementCaseId() != 0 || q.GetSupplementGroupId() != 0 {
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

// namePools 详情、原件和结论须选用同一份有效来源，不能固定选择失效的首行。
func (x *workSession) namePools(id int64) ([]*ent.HcmPerTaskPool, error) {
	if id <= 0 {
		return nil, roles.ErrForbidden
	}
	rows, err := x.namePoolRows(id)
	if err != nil || len(rows) < 2 {
		return rows, err
	}
	b := nameQueue{workSession: x}
	if err = b.load(rows); err != nil {
		return nil, err
	}
	// 同审多来源按原派发顺序取第一份仍能独立覆盖全组的资格。
	for _, row := range rows {
		if b.visibleTask(row) != nil {
			return []*ent.HcmPerTaskPool{row}, nil
		}
	}
	return nil, roles.ErrForbidden
}

// namePoolRows 只取本人待核池。多来源必须在重验后才能去重。
func (x *workSession) namePoolRows(id int64) ([]*ent.HcmPerTaskPool, error) {
	a := x.Actor
	q := x.Tx.HcmPerTaskPool.Query().Where(pool.TenantID(int64(a.TenantID)), pool.BookID(a.BookID),
		pool.MemberID(int64(a.MembershipID)), pool.ReviewIDNotNil(), pool.TaskIDIsNil(), pool.PrincipalKeyIsNil(), pool.ClosedAtIsNil())
	if id > 0 {
		q.Where(pool.ReviewID(id))
	}
	return q.Order(ent.Asc(pool.FieldReviewID, pool.FieldID)).All(x.ctx)
}

// nameTask 详情与结论仅回读本任务对应的一人。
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
	if r.CandidateID == nil {
		return nil, roles.ErrConflict
	}
	v, err := x.Tx.HcmPerPerson.Query().Where(person.TenantID(r.TenantID), person.ID(*r.CandidateID)).Only(x.ctx)
	if err != nil {
		return nil, err
	}
	return projectNameTask(r, d, v), nil
}

// newNameTask 只暴露任务定位、当前代次、状态和候选编号。
func newNameTask(r *ent.HcmPerReview, d *ent.HcmPerDocket) *api.NameTask {
	return &api.NameTask{ReviewId: r.ID, CaseId: d.CaseID, RevisionId: r.RevisionID, Generation: r.Generation,
		State: r.State, Version: r.Version, CandidateId: derefID(r.CandidateID), Verdict: derefString(r.Verdict)}
}

// projectNameTask 整组信息仅用于后台核权，投影只含本任务的候选。
func projectNameTask(r *ent.HcmPerReview, d *ent.HcmPerDocket, v *ent.HcmPerPerson) *api.NameTask {
	out := newNameTask(r, d)
	out.Candidates = []*api.NameCandidate{{CandidateId: v.ID, Version: v.Version, DisplayName: v.DisplayName, PersonNo: v.PersonNo}}
	return out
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
	applyNameDetail(out, detail)
	if detail.DocumentRequired {
		return nil
	}
	return x.nameFields(out, packet.Repo.Store, res)
}

// applyNameDetail 待补证时仍展示本次核实依据和已授权的原件定位。
func applyNameDetail(out *api.NameTask, detail data.NameDetail) {
	out.DocumentRequired, out.SupplementBasis = detail.DocumentRequired, detail.SupplementBasis
	out.Originals = nameOriginalRefs(detail.Files)
	if detail.Roster != nil {
		applyRosterDetail(out, detail.Roster)
	}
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

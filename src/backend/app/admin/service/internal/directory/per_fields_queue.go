// 变更资料权限前批量核对当前原单、修订、实际任务池和核对代次。
package directory

import (
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
)

// fieldQueue 单次预览或保存的一致快照，不读取原件。
type fieldQueue struct {
	*fieldPlan                               // 作用范围和核权依据
	docketRefs                               // 当前单据引用
	rows       []*ent.HcmPerDocket           // 受影响范围内尚未办结的登记
	tasks      map[int64][]*ent.HcmTask      // 修订上的未结束任务
	reviews    map[int64][]*ent.HcmPerReview // 未办结核对
	pool       []*ent.HcmPerTaskPool         // 任务或核对的当前候选
	tickets    map[int64]*approvalTicket     // 池化任务和待提交登记对应的真实原单
	ready      map[int64]bool                // 真实原单当前满足办理前提并已选定规则
	targets    map[int64]string              // 当前修订实际接收雇主
}

// recount 即便两个预览总数相同也要检查原单、候选和授权的代次。
func (p *fieldPlan) recount() (string, error) {
	impact := personnelImpact{tx: p.Tx, tenant: int64(p.Actor.TenantID)}
	x := fieldQueue{fieldPlan: p, tasks: map[int64][]*ent.HcmTask{}, reviews: map[int64][]*ent.HcmPerReview{}}
	x.docketRefs = docketRefs{personnelImpact: impact, roots: map[int64]*ent.HcmCase{}, versions: map[int64]*ent.HcmRevision{}, actions: map[int64]*ent.HcmExecution{}}
	rows, err := x.openDockets()
	if err != nil || len(rows) == 0 {
		return "", err
	}
	if err = x.loadQueue(); err != nil {
		return "", err
	}
	if err = x.counterpartFields(rows); err != nil {
		return "", err
	}
	return x.bookProofs(rows)
}

// bookProofs 按已锁定的业务账套分批重算，办理人和门店均不得借用另一账套的授权。
func (x *fieldQueue) bookProofs(rows []*ent.HcmPerDocket) (string, error) {
	batches := map[int64][]*ent.HcmPerDocket{}
	for _, row := range rows {
		if !fieldDocketFinished(row, x.roots[row.CaseID], x.docketRefs.versions[row.RevisionID], x.actions[row.RevisionID]) {
			batches[row.BookID] = append(batches[row.BookID], row)
		}
	}
	// 每个授权目录复用整批原单、修订及任务。账套按主键排序，确保凭证可重算。
	var proofs []string
	for _, book := range slices.Sorted(maps.Keys(batches)) {
		proof, err := x.bookProof(book, batches[book])
		if err != nil {
			return "", err
		}
		proofs = append(proofs, proof)
	}
	return orgDigest(proofs, x.tasks, x.reviews, x.pool), nil
}

// openDockets 双店涉及任一侧都复核，不在循环内访问数据库。
func (x *fieldQueue) openDockets() ([]*ent.HcmPerDocket, error) {
	var orgs []int64
	for _, id := range x.preview.Affected {
		orgs = append(orgs, int64(id))
	}
	rows, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(x.tenant),
		d.Or(d.And(d.CompanyKey(x.company), d.OrgIDIn(orgs...)), d.OtherOrgIDIn(orgs...))).Order(ent.Asc(d.FieldID)).
		Select(d.FieldCompanyKey, d.FieldKind, d.FieldRootCaseID,
			d.FieldID, d.FieldBookID, d.FieldTenantID, d.FieldVersion, d.FieldCaseID, d.FieldRevisionID, d.FieldStage, d.FieldFillMode, d.FieldSubjectKey,
			d.FieldOwnerMember, d.FieldOwnerBindingID, d.FieldOrgID, d.FieldOtherOrgID, d.FieldAllowedFields, d.FieldEffectiveOn, d.FieldBasisDigest).All(x.ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// 按原单收集关联编号，不为每个登记分别查任务。
	for _, row := range rows {
		x.withSides = x.withSides || row.OtherOrgID != nil
		x.cases = append(x.cases, row.CaseID)
		x.revisions = append(x.revisions, row.RevisionID)
	}
	return x.affectedDockets(rows)
}

// loadQueue 严格按原单、任务、核对、池、执行顺序批量读取。
func (x *fieldQueue) loadQueue() error {
	tasks, err := x.Tx.HcmTask.Query().Where(t.TenantID(x.tenant), t.RevisionIDIn(x.revisions...), t.StateIn("OPEN", "BLOCKED")).
		Order(ent.Asc(t.FieldID)).ForShare().Select(t.FieldID, t.FieldBookID, t.FieldRevisionID, t.FieldGeneration, t.FieldNodeCode, t.FieldAssigneeMemberID, t.FieldAssigneeBindingID, t.FieldPoolMode, t.FieldVersion).All(x.ctx)
	if err != nil {
		return err
	}
	// 用同一批任务编号加载本代候选，避免按人逐个查询。
	ids := make([]int64, 0, len(tasks))
	for _, task := range tasks {
		x.tasks[task.RevisionID] = append(x.tasks[task.RevisionID], task)
		ids = append(ids, task.ID)
	}
	if err = x.loadReviews(ids); err != nil {
		return err
	}
	return x.lockActions(x.ctx)
}

// loadReviews 旧任务只认原指派，不生成候选。新版复核代次、关闭时刻和原绑定。
func (x *fieldQueue) loadReviews(tasks []int64) error {
	reviews, err := x.Tx.HcmPerReview.Query().Where(r.TenantID(x.tenant), r.RevisionIDIn(x.revisions...), r.StateIn("OPEN", "PENDING", "WAITING")).
		Order(ent.Asc(r.FieldID)).ForShare().Select(r.FieldID, r.FieldBookID, r.FieldRevisionID, r.FieldGeneration, r.FieldKind, r.FieldVersion, r.FieldActorKey).All(x.ctx)
	if err != nil {
		return err
	}
	var ids []int64
	// 按原修订归集复核来源，避免从其他修订补入已失效的资格。
	for _, review := range reviews {
		x.reviews[review.RevisionID] = append(x.reviews[review.RevisionID], review)
		ids = append(ids, review.ID)
	}
	if len(tasks)+len(ids) == 0 {
		return nil
	}
	x.pool, err = x.Tx.HcmPerTaskPool.Query().Where(g.TenantID(x.tenant), g.ClosedAtIsNil(), g.Or(g.TaskIDIn(tasks...), g.ReviewIDIn(ids...))).
		Order(ent.Asc(g.FieldID)).ForShare().All(x.ctx)
	return err
}

// count 每张未结单只统计一次，每个待办步骤至少有一个有完整权限的自然人。
func (x *fieldQueue) count(row *ent.HcmPerDocket) string {
	rev, root := x.docketRefs.versions[row.RevisionID], x.roots[row.CaseID]
	x.preview.InProgress++
	people := map[string]bool{}
	valid := row.BookID == x.primary[uint32(row.OrgID)] && docketRevisionMatches(row, root, rev)
	if !valid || !x.candidates(row, people) {
		x.preview.Blocked++
	}
	x.preview.Eligible += uint32(len(people))
	return orgDigest(row, root, rev, x.actions[row.RevisionID], slices.Sorted(maps.Keys(people)))
}

// fieldDocketFinished 资料权限只为在办单据重算候选，取消办理保留原入职草稿供重新发起。
func fieldDocketFinished(d *ent.HcmPerDocket, c *ent.HcmCase, r *ent.HcmRevision, e *ent.HcmExecution) bool {
	// 已送审的取消、未入职和异常终止都须核正式执行凭据。
	if docketFinished(d, c, r, e) {
		return true
	}
	if e != nil || d.Kind != "ENTRY" || d.Stage != "CANCELLED" || d.CaseID != d.RootCaseID {
		return false
	}
	return docketRevisionMatches(d, c, r) && r.FormKey == "entry" && r.ApprovalState == "DRAFT" && r.SubmittedAt == nil
}

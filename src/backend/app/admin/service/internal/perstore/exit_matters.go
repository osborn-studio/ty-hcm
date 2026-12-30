// 恢复在人员锁内按真实业务轴和两端主体核查他司在办。
package perstore

import (
	"context"
	"entgo.io/ent/dialect/sql"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// checkMatters 合拆登记可能只记了另一侧，须从修订还原两端后再筛同人。
func (r *ExitRecovery) checkMatters(ctx context.Context, tx *ent.Tx, x matterScope) error {
	o := x.owner
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(o.TenantID), d.StageNotIn("APPLIED", "TERMINATED", "COMPLETED", "VOID", "CANCELLED", "CLOSED"),
		d.KindIn("ENTRY", "REHIRE", "ENTRY_DATE", "ENTRY_EXEC", "ENTRY_CLOSE", "ENTRY_RESUME", "TRANSFER", "MOVE", "RESOLUTION", "MERGE", "SPLIT"),
		d.Or(d.PersonIDIn(x.people...), d.SubjectKeyIn(x.keys...), d.KindIn("RESOLUTION", "MERGE", "SPLIT"))).Order(ent.Asc(d.FieldID)).ForUpdate().All(ctx)
	if err != nil || len(docs) == 0 {
		return err
	}
	var ids []int64
	for _, row := range docs {
		ids = append(ids, row.RevisionID)
	}
	// 仅从本租户各原单的当前修订解出目标公司和实际办理阶段。
	rows, err := tx.HcmRevision.Query().Where(v.TenantID(o.TenantID), v.IDIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	byID := map[int64]*ent.HcmRevision{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	return r.matchMatters(x, docs, byID)
}

// matchMatters 共用双向冲突矩阵，历史补回不改变其他公司现卡。
func (r *ExitRecovery) matchMatters(x matterScope, docs []*ent.HcmPerDocket, byID map[int64]*ent.HcmRevision) error {
	x.next.Kind, x.next.Stage, x.next.Company, x.next.ID = "RESTORE", "PENDING", x.owner.CompanyKey, x.owner.CaseID
	x.next.ChangesShared, x.next.Period.From = !r.HistoryOnly, r.From.Format(time.DateOnly)
	for _, row := range docs {
		if row.Kind != "ENTRY" && row.Kind != "REHIRE" && (matterStage(row) == "DRAFT" || row.Stage == "RETURNED" || row.Stage == "WITHDRAWN") {
			continue
		}
		m, err := readMatter(row, byID[row.RevisionID])
		if err != nil {
			return err
		}
		// 仅供内部定位，不能将冲突结果直接交给客户端。
		m.Visible = true
		r.addMatter(&x, row, m)
	}
	if hit, err := per.CheckMatters(x.next, x.rows); err != nil {
		r.locateConflict(docs, hit.CaseID)
		return flow.ErrConflict
	}
	return nil
}

// locateConflict 只记录实际拦截的修订，展示须另核目标账套当前权限。
func (r *ExitRecovery) locateConflict(docs []*ent.HcmPerDocket, id int64) {
	for _, docket := range docs {
		if docket.CaseID == id {
			r.BlockingRevision = docket.RevisionID
			return
		}
	}
}

// addMatter 已发未送的他司入职在恢复办理后失效，不能因未填日期阻断恢复。
func (r *ExitRecovery) addMatter(x *matterScope, row *ent.HcmPerDocket, m per.Matter) {
	if slices.Contains(x.keys, m.Other) {
		m.Other, m.Subject = m.Subject, m.Other
	}
	if !slices.Contains(x.keys, m.Subject) && (row.PersonID == nil || !slices.Contains(x.people, *row.PersonID)) {
		return
	}
	m.Subject = x.next.Subject
	if m.Kind == "REHIRE" {
		m.Kind = "ENTRY"
		if m.Stage == "DRAFT" {
			m.Stage = "ISSUED"
		}
	}
	// 同公司未审的重新入职仍应拦住。
	if m.Kind == "ENTRY" && m.Company != x.next.Company && (m.Stage == "ISSUED" || m.Stage == "RETURNED" || m.Stage == "WITHDRAWN") {
		if !r.HistoryOnly {
			r.Entries = append(r.Entries, row.RevisionID)
		}
		return
	}
	x.rows = append(x.rows, m)
}

// InvalidateEntries 只在办理恢复的同一事务中关闭旧范围待核，保留入职表单和历史核查。
func (r *ExitRecovery) InvalidateEntries(ctx context.Context, tx *ent.Tx, tenant int64, basis string) error {
	if r == nil || len(r.Entries) == 0 {
		return nil
	}
	ids, err := tx.HcmPerReview.Query().Where(c.TenantID(tenant), c.RevisionIDIn(r.Entries...), c.StateNEQ("INVALID")).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		if err = r.closeReviews(ctx, tx, ids); err != nil {
			return err
		}
	}
	// 已锁的当前修订必须仍然一一对应，失效与恢复一起提交或回滚。
	n, err := tx.HcmPerDocket.Update().Where(d.TenantID(tenant), d.RevisionIDIn(r.Entries...)).SetBasisDigest(basis).AddMatchEpoch(1).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != len(r.Entries) {
		return flow.ErrConflict
	}
	return r.resumeAccess(ctx, tx, tenant)
}

// closeReviews 旧任务不再能签署，原结论保留追溯。
func (r *ExitRecovery) closeReviews(ctx context.Context, tx *ent.Tx, ids []int64) error {
	if _, err := tx.HcmPerTaskPool.Update().Where(p.ReviewIDIn(ids...), p.ClosedAtIsNil()).SetClosedAt(r.At).SetUpdatedAt(r.At).AddVersion(1).Save(ctx); err != nil {
		return err
	}
	_, err := tx.HcmPerReview.Update().Where(c.IDIn(ids...)).SetState("INVALID").SetUpdatedAt(r.At).AddVersion(1).Save(ctx)
	return err
}

// resumeAccess 恢复工作时同步已核同人的专用入口，避免本人读状态后才切换访问版本。
func (r *ExitRecovery) resumeAccess(ctx context.Context, tx *ent.Tx, tenant int64) error {
	if r.HistoryOnly || len(r.Entries) == 0 {
		return nil
	}
	ids := make([]any, len(r.Entries))
	for i, id := range r.Entries {
		ids[i] = id
	}
	// 只限原账套、同一单、同一本人有效绑定。旧代次和令牌不升级，不增加授权。
	return tx.HcmPerEntryAccess.Update().Where(a.TenantID(tenant), a.Dedicated(true), a.StateIn("WRITABLE", "READ_ONLY"),
		a.Or(a.ExpiresAtIsNil(), a.ExpiresAtGT(r.At)), func(s *sql.Selector) {
			doc, bind := sql.Table(d.Table), sql.Table(b.Table)
			match := sql.Select(doc.C(d.FieldID)).From(doc).Join(bind).On(doc.C(d.FieldSubjectKey), bind.C(b.FieldPersonKey))
			match.Where(sql.And(sql.EQ(doc.C(d.FieldTenantID), tenant), sql.In(doc.C(d.FieldRevisionID), ids...),
				sql.ColumnsEQ(doc.C(d.FieldCaseID), s.C(a.FieldCaseID)), sql.ColumnsEQ(doc.C(d.FieldBookID), s.C(a.FieldBookID)),
				sql.ColumnsEQ(bind.C(b.FieldID), s.C(a.FieldBindingID)), sql.ColumnsEQ(bind.C(b.FieldUserID), s.C(a.FieldUserID)),
				sql.IsNull(bind.C(b.FieldEndedAt)), sql.LTE(bind.C(b.FieldBoundAt), r.At)))
			s.Where(sql.Exists(match))
		}).SetDedicated(false).AddVersion(1).Exec(ctx)
}

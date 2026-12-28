// 在企业锁内核对根单关联改期。只看真实修订及执行回执，不靠是否已经新增切片判断。
package data

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// CheckChildren 整单关闭和重开前先核清每份关联改动。子单自己退新增不受父单影响。
func (q SeatDocument) CheckChildren(ctx context.Context, tx *ent.Tx) error {
	open, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.TenantID), d.CaseIDNEQ(q.CaseID),
		d.Or(d.RootCaseID(q.CaseID), d.ParentRevisionID(q.RevisionID)), pendingChild).Exist(ctx)
	if err == nil && open {
		return orgfacts.ErrConflict
	}
	return err
}

// pendingChild 排除本账当前修订已经有明确结束凭据的子单，缺证据和结果未明仍拦。
func pendingChild(s *sql.Selector) {
	doc, rev, exec := sql.Table(c.Table), sql.Table(r.Table), sql.Table(e.Table)
	done := sql.Select(rev.C(r.FieldID)).From(rev).Join(doc).On(rev.C(r.FieldCaseID), doc.C(c.FieldID)).
		LeftJoin(exec).On(exec.C(e.FieldRevisionID), rev.C(r.FieldID))
	// 缺少实际当前修订，或改期已换版，均不得按旧状态解锁。
	done.Where(sql.And(sql.ColumnsEQ(doc.C(c.FieldTenantID), s.C(d.FieldTenantID)), sql.ColumnsEQ(doc.C(c.FieldBookID), s.C(d.FieldBookID)),
		sql.ColumnsEQ(doc.C(c.FieldID), s.C(d.FieldCaseID)), sql.EQ(doc.C(c.FieldBusinessCode), "PER"),
		sql.ColumnsEQ(rev.C(r.FieldTenantID), s.C(d.FieldTenantID)), sql.ColumnsEQ(rev.C(r.FieldBookID), s.C(d.FieldBookID)),
		sql.ColumnsEQ(rev.C(r.FieldID), s.C(d.FieldRevisionID)), sql.ColumnsEQ(rev.C(r.FieldRevisionNo), doc.C(c.FieldCurrentNo)),
		childClosed(rev, exec)))
	s.Where(sql.NotExists(done))
}

// childClosed 已批准的改期须有成功回执或独立终止证据，不以单据展示状态代替。
func childClosed(rev, exec *sql.SelectTable) *sql.Predicate {
	unused := sql.And(sql.IsNull(exec.C(e.FieldID)), sql.In(rev.C(r.FieldApprovalState), "RETURNED", "WITHDRAWN", "VOID"))
	applied := sql.And(sql.EQ(exec.C(e.FieldState), "APPLIED"), sql.NEQ(exec.C(e.FieldReceiptKey), ""), sql.NEQ(exec.C(e.FieldResultRef), ""))
	stopped := sql.And(sql.EQ(exec.C(e.FieldState), "TERMINATED"), sql.NEQ(exec.C(e.FieldEvidenceRef), ""),
		sql.IsNull(exec.C(e.FieldReceiptKey)), sql.IsNull(exec.C(e.FieldResultRef)))
	// 核对执行的企业、账套和修订。
	return sql.Or(unused, sql.And(sql.EQ(rev.C(r.FieldApprovalState), "APPROVED"), sql.NotNull(exec.C(e.FieldFinishedAt)),
		sql.ColumnsEQ(rev.C(r.FieldTenantID), exec.C(e.FieldTenantID)), sql.ColumnsEQ(rev.C(r.FieldBookID), exec.C(e.FieldBookID)),
		sql.Or(applied, stopped)))
}

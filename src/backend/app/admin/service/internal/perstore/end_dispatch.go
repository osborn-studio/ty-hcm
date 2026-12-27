// 提前结束兼岗前在锁内读取该段已派出和预约中的支援。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// EndDispatchQuery 只按企业、人员根和目标段读取派出事实。
type EndDispatchQuery struct {
	Tenant   int64           // 企业
	PersonID int64           // 人员根
	Subject  string          // 正式人员键
	Company  string          // 原公司
	Segment  string          // 要结束的兼岗段号
	ParentID int64           // 目标兼岗段行号，限定实际派出关系
	Period   orgfacts.Period // 本次可能改写的期间
}

// EndDispatches 读取全部相关在办及已生效事实，仅返回该兼岗派出的支援。
func EndDispatches(ctx context.Context, tx *ent.Tx, q EndDispatchQuery) ([]per.Matter, error) {
	if tx == nil || !q.valid() {
		return nil, orgfacts.ErrInvalid
	}
	// 在办原单与已生效支援段分别读取，避免漏掉未换代事实。
	pending, err := endPendingDispatch(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	effective, err := endEffectiveDispatch(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	return append(pending, effective...), nil
}

// valid 缺少定位企业、人员、公司或目标段任一依据都不能按空集处理。
func (q EndDispatchQuery) valid() bool {
	return q.Tenant >= 1 && q.PersonID >= 1 && q.Subject != "" && q.Company != "" && q.Segment != "" && q.ParentID >= 1
}

// endPendingDispatch 读取尚未完结的异动原单并按实际派出关系筛选。
func endPendingDispatch(ctx context.Context, tx *ent.Tx, q EndDispatchQuery) ([]per.Matter, error) {
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.PersonID(q.PersonID), d.Kind("MOVE"),
		d.StageNotIn("APPLIED", "TERMINATED", "CANCELLED", "VOID", "COMPLETED", "RETURNED", "WITHDRAWN")).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	// 批量读取当前修订后，再按原单业务轴还原支援。
	byID, err := endRevisionMap(ctx, tx, q.Tenant, docs)
	if err != nil {
		return nil, err
	}
	out := make([]per.Matter, 0, len(docs))
	for _, doc := range docs {
		m, err := readMatter(doc, byID[doc.RevisionID])
		if err != nil {
			return nil, err
		}
		// 只有该兼岗实际派出的支援参与结束前检查。
		if m.Kind == "SUPPORT" && m.ParentSegment == q.Segment {
			out = append(out, m)
		}
	}
	return out, nil
}

// endRevisionMap 批量读取原单当前修订，不逐单查询。
func endRevisionMap(ctx context.Context, tx *ent.Tx, tenant int64, docs []*ent.HcmPerDocket) (map[int64]*ent.HcmRevision, error) {
	ids := make([]int64, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.RevisionID)
	}
	revs, err := tx.HcmRevision.Query().Where(r.TenantID(tenant), r.IDIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*ent.HcmRevision, len(revs))
	for _, rev := range revs {
		byID[rev.ID] = rev
	}
	return byID, nil
}

// endEffectiveDispatch 未换代的支援段本身也是已生效事实，按父段行号精确匹配。
func endEffectiveDispatch(ctx context.Context, tx *ent.Tx, q EndDispatchQuery) ([]per.Matter, error) {
	rows, err := tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.Kind("SECONDMENT"), s.ReplacedByIsNil(), s.ParentIDIn(q.ParentID)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]per.Matter, 0, len(rows))
	for _, row := range rows {
		out = append(out, per.Matter{Tenant: q.Tenant, Subject: q.Subject, ID: row.ID, Kind: "SUPPORT", Stage: "EFFECTIVE",
			Company: q.Company, Period: workPeriod(row.ValidFrom, row.ValidUntil), ParentSegment: q.Segment})
	}
	return out, nil
}

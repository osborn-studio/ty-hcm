// 提前结束兼岗前在锁内读取该段已派出和预约中的支援。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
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
	Period   orgfacts.Period // 本次可能改写的期间
}

// EndDispatches 读取全部相关在办及已生效事实，仅返回该兼岗派出的支援。
func EndDispatches(ctx context.Context, tx *ent.Tx, q EndDispatchQuery) ([]per.Matter, error) {
	if tx == nil || q.Tenant < 1 || q.PersonID < 1 || q.Subject == "" || q.Company == "" || q.Segment == "" {
		return nil, orgfacts.ErrInvalid
	}
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.PersonID(q.PersonID), d.Kind("MOVE"),
		d.StageNotIn("APPLIED", "TERMINATED", "CANCELLED", "VOID", "COMPLETED", "RETURNED", "WITHDRAWN")).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.RevisionID)
	}
	revs, err := tx.HcmRevision.Query().Where(r.TenantID(q.Tenant), r.IDIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*ent.HcmRevision{}
	for _, rev := range revs {
		byID[rev.ID] = rev
	}
	out := make([]per.Matter, 0, len(docs))
	for _, doc := range docs {
		m, err := readMatter(doc, byID[doc.RevisionID])
		if err != nil {
			return nil, err
		}
		if m.Kind == "SUPPORT" && m.ParentSegment == q.Segment {
			out = append(out, m)
		}
	}
	// 未换代的支援段本身也是已生效事实，按派生出它的兼岗精确匹配。
	rows, err := tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.Kind("SECONDMENT"), s.ReplacedByIsNil(), s.ParentIDIn(partID(ctx, tx, q)...)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out = append(out, per.Matter{Tenant: q.Tenant, Subject: q.Subject, ID: row.ID, Kind: "SUPPORT", Stage: "EFFECTIVE",
			Company: q.Company, Period: workPeriod(row.ValidFrom, row.ValidUntil), ParentSegment: q.Segment})
	}
	return out, nil
}

// partID 只按段号反查本企业目标兼岗，避免跨企业拼接支援。
func partID(ctx context.Context, tx *ent.Tx, q EndDispatchQuery) []int64 {
	id, err := tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.SegmentNo(q.Segment), s.ReplacedByIsNil()).OnlyID(ctx)
	if err != nil {
		return nil
	}
	return []int64{id}
}

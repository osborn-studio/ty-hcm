// 原单资料清除后只交付获权字段的清除日期。
package data

import (
	"context"
	"maps"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// ExcludeCleared 先核对当前版本的资料引用，再剔除已清除项。
func (q *EntryUnsealQuery) ExcludeCleared(ctx context.Context, tx *ent.Tx) (map[string]string, error) {
	if len(q.Allowed) == 0 {
		return nil, nil
	}
	keys, err := q.wanted()
	if err != nil {
		return nil, err
	}
	ids, err := q.currentRefs(keys)
	if err != nil {
		return nil, err
	}
	// 仅查同一原单的清除回执，不读取密文和对象路径。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.Docket.TenantID), s.CaseID(q.Docket.CaseID), s.IDIn(ids...), s.EraseState("PURGED"), s.PurgedAtNotNil()).Select(s.FieldID, s.FieldPurgedAt).All(ctx)
	if err != nil {
		return nil, err
	}
	dates := map[int64]string{}
	for _, r := range rows {
		dates[r.ID] = r.PurgedAt.UTC().Format(time.DateOnly)
	}
	return q.keepLive(keys, dates), nil
}

// keepLive 多个叶子共用一份密文时只标注已获权的叶子。
func (q *EntryUnsealQuery) keepLive(keys []string, dates map[int64]string) map[string]string {
	q.Allowed = nil
	out := map[string]string{}
	for _, k := range keys {
		if date := dates[unsealRef(q.Form, k)]; date != "" {
			out[k] = date
		} else {
			q.Allowed = append(q.Allowed, k)
		}
	}
	return out
}

// ExcludeCleared 仅在本人详情的读副本上剔除清除项，保留原稿用于核验。
func (e *SelfEntry) ExcludeCleared(ctx context.Context, tx *ent.Tx) (map[string]string, error) {
	own, _ := selfValueGroups(e.Form)
	q := EntryUnsealQuery{Docket: e.Row, Form: e.Form, Fields: own, Allowed: own}
	dates, err := q.ExcludeCleared(ctx, tx)
	if err != nil || len(dates) == 0 {
		return dates, err
	}
	e.Form.Content.Fields = maps.Clone(e.Form.Content.Fields)
	for k := range dates {
		delete(e.Form.Content.Fields, k)
	}
	return dates, nil
}

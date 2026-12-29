// 列表批量读取同一批代录证据。单据办理仍由原有核验入口校验。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// PageProxyResponses 同一账套内仅取可见修订末次证据，不用历史签字覆盖新版异议。
func PageProxyResponses(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) (map[int64]string, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	first := docs[0]
	byID := map[int64]*ent.HcmPerDocket{}
	var ids []int64
	for _, d := range docs {
		if d.BookID == first.BookID && d.TenantID == first.TenantID {
			byID[d.RevisionID] = d
			ids = append(ids, d.RevisionID)
		}
	}
	// 沿用原单核验的有效版本顺序。
	rows, err := tx.HcmPerEvidence.Query().Where(e.TenantID(first.TenantID), e.BookID(first.BookID), e.RevisionIDIn(ids...), e.EventKey("ENTRY_PROXY")).Order(ent.Desc(e.FieldEdition)).All(ctx)
	if err != nil {
		return nil, err
	}
	return pageResponses(byID, rows)
}

// pageResponses 换代或暂存后的旧确认不能开放到岗操作。
func pageResponses(byID map[int64]*ent.HcmPerDocket, rows []*ent.HcmPerEvidence) (map[int64]string, error) {
	result := map[int64]string{}
	for _, row := range rows {
		d := byID[row.RevisionID]
		if d == nil {
			continue
		}
		delete(byID, row.RevisionID)
		v, err := readProxyBasis(row, d)
		if err != nil {
			return nil, err
		}
		// 正常换代和更正沿用原有判断，失配证据不产生确认。
		if v.Record.Current(d.OwnerEpoch, d.FillEpoch, v.Record.Edition) && v.Form == digest(d.Form) || v.renew(d) {
			result[d.RevisionID] = v.Record.Response
		}
	}
	return result, nil
}

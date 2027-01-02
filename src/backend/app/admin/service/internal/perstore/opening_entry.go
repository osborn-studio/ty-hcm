// 名单送核和采用共用企业内同根入职查询，沿用发单的阶段映射。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// closedEntry 入职单不再占用本人的阶段。未列出的阶段一律算在办。
var closedEntry = []string{"APPLIED", "TERMINATED", "COMPLETED", "CANCELLED", "VOID", "CLOSED"}

// EntriesClosed 按原单号批量核对入职是否都已办结，缺少原单时按没有办结处理。
func EntriesClosed(ctx context.Context, tx *ent.Tx, tenant int64, cases []int64) (bool, error) {
	ids, err := tx.HcmPerDocket.Query().Where(d.TenantID(tenant), d.Kind("ENTRY"), d.CaseIDIn(cases...), d.StageIn(closedEntry...)).
		ForShare().IDs(ctx)
	return len(ids) == len(cases), err
}

// OpeningEntries 从同一自然人的所有键和档案查未结入职，不限现有工作公司。
func OpeningEntries(ctx context.Context, tx *ent.Tx, subject per.Matter) ([]per.Matter, error) {
	scope := matterScope{next: subject, owner: &ent.HcmPerDocket{}}
	if err := scope.subjects(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(subject.Tenant), d.Kind("ENTRY"),
		d.Or(d.SubjectKeyIn(scope.keys...), d.PersonIDIn(scope.people...)), d.StageNotIn(closedEntry...)).Order(d.ByID()).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	// 填写、待补交及核验均自发单起排他，改期不解除原入职。
	out := make([]per.Matter, 0, len(rows))
	for _, row := range rows {
		if row.CompanyKey == "" || row.CaseID <= 0 {
			return nil, roles.ErrConflict
		}
		out = append(out, per.Matter{Tenant: subject.Tenant, Subject: subject.Subject, ID: row.CaseID, Kind: "ENTRY", Stage: matterStage(row), Company: row.CompanyKey, Period: orgfacts.Period{From: subject.Period.From}})
	}
	return out, nil
}

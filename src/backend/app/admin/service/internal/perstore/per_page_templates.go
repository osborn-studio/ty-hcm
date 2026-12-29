// 导入菜单按业务日批量择期，下载或继续时仍由原模板读取重验。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/perfile"
	"slices"
)

// FileTemplate 只给获权门店的选择器，不返回签署原件。
type FileTemplate struct {
	ID      int64   // 核准版本
	Kind    string  // 新人或启用
	Key     string  // 经办传回的业务键
	Company string  // 模板公司
	Units   []int64 // 当前账套须再取授权交集
}

// FileTemplates 一次取齐当前生效模板及双签依据。
func (q Lookup) FileTemplates(ctx context.Context, db *ent.Client) ([]FileTemplate, error) {
	rows, err := db.HcmPerPolicy.Query().Where(p.TenantID(q.Tenant), p.Kind("TEMPLATE"), p.StateIn("CONFIRMED", "LEGACY"), p.ValidFromLTE(q.Day), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(q.Day))).Order(p.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	people, err := policySigners(ctx, db, rows)
	if err != nil {
		return nil, err
	}
	return q.uniqueTemplates(rows, payBatch{signers: people}), nil
}

// uniqueTemplates 同键多份同时命中时，禁止客户端任选一份。
func (q Lookup) uniqueTemplates(rows []*ent.HcmPerPolicy, b payBatch) []FileTemplate {
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.PolicyKey]++
	}

	var out []FileTemplate
	for _, r := range rows {
		if counts[r.PolicyKey] == 1 && b.usable(r, q.Day) {
			if opt, ok := q.templateChoice(r); ok {
				out = append(out, opt)
			}
		}
	}
	return out
}

// templateChoice 用核准模板的固定列核对用途，不能仅凭名称决定。
func (q Lookup) templateChoice(r *ent.HcmPerPolicy) (FileTemplate, bool) {
	var s materialPolicy
	if decode(r.Spec, &s) != nil || !s.validTemplate() || !slices.Contains(s.Books, q.Book) {
		return FileTemplate{}, false
	}
	l := perfile.HireLayout
	if s.Subtype == "HISTORY" {
		l = perfile.OpeningLayout
	}
	return FileTemplate{r.ID, s.Subtype, r.PolicyKey, s.Company, s.Units}, l.MatchesTemplate(s.Subtype, s.CheckVersion, s.Columns)
}

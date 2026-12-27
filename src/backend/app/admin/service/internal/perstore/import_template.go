// 新模板只读取独立核准的当期版本，旧批按原引用另行回读。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportTemplateRef 只传给登记与预检，签认原文和个人资料不出事务。
type ImportTemplateRef struct {
	ID       int64  // 预发登记所需的核准模板号
	Revision string // 预检及选组重验用的原版凭据
	Company  string // 核准模板适用公司
}

// LoadImportTemplate 以经办人获权的实际门店、账套和当地日期核对模板。
func LoadImportTemplate(ctx context.Context, db *ent.Client, q Lookup, layout perfile.ImportLayout) (ImportTemplateRef, error) {
	// 只走新用途择期，审批号及旧版读取许可不能替代新签认。
	row, err := q.PolicyAt(ctx, db, PolicyRead{Kind: "TEMPLATE", Key: q.Key})
	if err != nil {
		return ImportTemplateRef{}, err
	}
	// 复用独立核准的严格格式及摘要，禁止仅凭工作表名确认用途。
	var spec materialPolicy
	if decode(row.Spec, &spec) != nil || !layout.MatchesTemplate(spec.Subtype, spec.CheckVersion, spec.Columns) {
		return ImportTemplateRef{}, roles.ErrConflict
	}
	return ImportTemplateRef{ID: row.ID, Revision: policySignature(row), Company: spec.Company}, nil
}

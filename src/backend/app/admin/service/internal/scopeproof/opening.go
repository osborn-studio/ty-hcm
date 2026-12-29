// 在职录入按业务账套清单的原有批量授权结果重核共用资料。
package scopeproof

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/pkg/entgo/viewer"
)

// OpeningInspections 使用当前成员在各个授权账套的独立判定，数据库不按账套逐个查询。
func OpeningInspections(ctx context.Context, db *ent.Client, k Key) (map[int64]Inspection, error) {
	s, err := principal(viewer.NewSystemViewerContext(ctx), db, k)
	if err != nil || s == nil {
		return nil, err
	}
	assignments, err := s.currentAssignments()
	if err != nil {
		return nil, err
	}
	books, err := s.enabledBooks(assignments).Order(ent.Asc(hcmbook.FieldID)).All(s.ctx)
	if err != nil || len(books) == 0 {
		return nil, err
	}
	// 与业务账套选择共用组织、直授和角色范围。
	data, err := s.activities(books, assignments)
	if err != nil {
		return nil, err
	}
	return data.openingResults()
}

// openingResults 在已加载范围中形成逐账套判定。
func (data batch) openingResults() (map[int64]Inspection, error) {
	var err error
	out := map[int64]Inspection{}
	for id, a := range data {
		out[id], err = a.openingInspection()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// openingInspection 保持原来的个人拒绝和分配交集，禁止跨账拼接。
func (a *activity) openingInspection() (Inspection, error) {
	allowed, err := a.combine(a.refs, a.grants)
	if err != nil {
		return Inspection{}, err
	}
	out := Inspection{Rows: a.personal, denied: a.denied}
	for _, s := range a.scopes {
		if row, ok := a.row(s, allowed[s.GrantID]); ok {
			out.Rows = append(out.Rows, row)
		}
	}
	return out, nil
}

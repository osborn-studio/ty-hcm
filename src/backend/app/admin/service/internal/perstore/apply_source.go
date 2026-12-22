// 将人员表主键和姓名同受控原件核对，不把原件中的个人信息回传。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportOrigin 复用相同的身份核验、版本、门店和核准范围。
func (q Lookup) ImportOrigin(ctx context.Context, db *ent.Client, person map[string]string) (string, string, error) {
	s, err := q.loadSource(ctx, db)
	if err != nil {
		return "", "", err
	}
	if person["人员号"] != s.row.External || person["姓名"] != "" && person["姓名"] != s.row.Name {
		return "", "", roles.ErrConflict
	}
	if doc := person["证件类型"]; doc != "" && doc != s.row.DocumentType {
		return "", "", roles.ErrConflict
	}
	return s.scope.Company, s.scope.FileDigest, nil
}

// 入职只暴露受控引用，不将核验标识或姓名放入草稿。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// DraftSource 在同一企业来源规则下复用查重入口的原件核验。
func (q Lookup) DraftSource(ctx context.Context, db *ent.Client) (company, sum string, err error) {
	company, sum, _, err = q.EntryOrigin(ctx, db)
	return
}

// EntryOrigin 业务来源系统取自同一份核准记录，只在服务内部使用。
func (q Lookup) EntryOrigin(ctx context.Context, db *ent.Client) (company, sum, domain string, err error) {
	s, err := q.loadSource(ctx, db)
	if err != nil {
		return "", "", "", err
	}
	return s.scope.Company, s.scope.FileDigest, s.scope.Domain, nil
}

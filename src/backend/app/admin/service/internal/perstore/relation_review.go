// 转全职与原单办理共用同一套企业在办事实，不按个人目录过滤。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// RelationReview 从已锁原单读取本次实际变更期间和所有相关在办事项。
func RelationReview(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, r *ent.HcmRevision) (per.RelationChange, error) {
	m, err := readMatter(d, r)
	if err != nil || m.Kind != "TYPE" || d.EmploymentID == nil {
		return per.RelationChange{}, roles.ErrConflict
	}
	m.Stage = "PENDING"
	scope := matterScope{owner: d, next: m}
	rows, err := scope.load(ctx, tx)
	if err != nil {
		return per.RelationChange{}, err
	}
	return per.RelationChange{Application: m, Matters: rows, MattersComplete: true}, nil
}

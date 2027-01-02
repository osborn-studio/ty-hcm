package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
)

// ResumePersonnel 定时任务入口：已受理满一分钟仍没有结果的到岗、改期后到岗和合并档案，按原编号接着办。
// 资料仓储与页面办理同一套，不带登录人和令牌，资格只看原确认人现在还有没有。
func (s *Platform) ResumePersonnel(ctx context.Context, db *ent.Client) (int, error) {
	job := directory.PersonnelResume{Open: func(tenant uint32, book int64) directory.Workflow {
		return s.workflowFor(identity.Actor{TenantID: tenant, BookID: book}, "PER", "")
	}}
	return job.Run(ctx, db)
}

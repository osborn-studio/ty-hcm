// 审批只读详情复用统一入口日志、选账和人员请求保护。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ReadPersonnelPageCompare 入参只定位当前任务，身份和可读范围均从服务端重取。
func (s *Platform) ReadPersonnelPageCompare(ctx context.Context, in *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	ctx = directory.WithEntryStop(ctx, decideEntryStop)
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelCompareReply, error) {
		return w.PageCompare(ctx, in)
	})
}

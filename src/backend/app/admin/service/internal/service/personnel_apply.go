// 分组、选组和确认复用受控的文件请求入口。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// PersonnelImportGroups 同时检查实际会话、消息大小和已声明字段。
func (s *Platform) PersonnelImportGroups(ctx context.Context, in *api.PersonnelImportBatchRequest) (*api.PersonnelImportGroupsReply, error) {
	return importCall(ctx, s, in, directory.SelfAccess.ImportGroups)
}

// PersonnelImportSelect 同时检查实际会话、消息大小和已声明字段。
func (s *Platform) PersonnelImportSelect(ctx context.Context, in *api.PersonnelImportSelectRequest) (*api.PersonnelImportSelectionReply, error) {
	return importCall(ctx, s, in, directory.SelfAccess.ImportSelect)
}

// PersonnelImportConfirm 按原始受理及可选的选择引用确认。
func (s *Platform) PersonnelImportConfirm(ctx context.Context, in *api.PersonnelImportConfirmRequest) (*api.PersonnelImportGroupsReply, error) {
	if s.legacyDisabled {
		return importCall(ctx, s, in, directory.SelfAccess.LegacyImportReceipt)
	}
	return importCall(ctx, s, in, directory.SelfAccess.ImportConfirm)
}

// PublishPersonnelHistoryRule 仅发布历史复核节点，权限同其他固定审批规则。
func (s *Platform) PublishPersonnelHistoryRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.FixedRule, error) { return w.PublishHistoryRule(ctx, in) })
}

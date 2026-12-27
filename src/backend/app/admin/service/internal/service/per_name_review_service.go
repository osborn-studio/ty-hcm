// 同名核对只开放本人任务池内的待办、回读和结论，不接收页面候选或摘要。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ListNameTasks 被派到的 HR 只看到本人的待核任务。
func (s *Platform) ListNameTasks(ctx context.Context, in *api.NameTaskQuery) (*api.NameTaskPage, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameTaskPage, error) { return w.ListNameTasks(ctx, in) })
}

// GetNameTask 回读整组候选及当前结论。
func (s *Platform) GetNameTask(ctx context.Context, in *api.NameTaskQuery) (*api.NameTask, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameTask, error) { return w.GetNameTask(ctx, in) })
}

// DecideNameTask 当面核对结论由目录在锁内重验来源、候选和原件核看。
func (s *Platform) DecideNameTask(ctx context.Context, in *api.NameDecision) (*api.NameDecisionReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameDecisionReply, error) { return w.DecideNameTask(ctx, in) })
}

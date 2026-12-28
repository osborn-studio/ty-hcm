// 交接事项查看、办结、更正与人工核对沿用选账、原文校验和日志保护的统一受理。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ReadPersonnelFollowups 回读原单上的事项版本和说明。
func (s *Platform) ReadPersonnelFollowups(ctx context.Context, in *api.PersonnelFollowupQuery) (*api.PersonnelFollowupReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupReply, error) {
		return w.ReadFollowups(ctx, in)
	})
}

// ClosePersonnelFollowup 责任人办结本人在无下游系统时负责的人工事项。
func (s *Platform) ClosePersonnelFollowup(ctx context.Context, in *api.PersonnelFollowupClose) (*api.PersonnelFollowupReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupReceipt, error) {
		return w.CloseFollowup(ctx, in)
	})
}

// CorrectPersonnelFollowup 对已完成事项追加下一版。
func (s *Platform) CorrectPersonnelFollowup(ctx context.Context, in *api.PersonnelFollowupCorrect) (*api.PersonnelFollowupReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupReceipt, error) {
		return w.CorrectFollowup(ctx, in)
	})
}

// AddPersonnelFollowupNote 追加纯说明证据，不改原结论。
func (s *Platform) AddPersonnelFollowupNote(ctx context.Context, in *api.PersonnelFollowupNoteRequest) (*api.PersonnelFollowupReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupReceipt, error) {
		return w.AddFollowupNote(ctx, in)
	})
}

// ManualCheckPersonnelFollowup 无外部系统时将投递意图转人工核对。
func (s *Platform) ManualCheckPersonnelFollowup(ctx context.Context, in *api.PersonnelFollowupManualCheck) (*api.PersonnelFollowupDeliveryReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupDeliveryReceipt, error) {
		return w.ManualCheckFollowup(ctx, in)
	})
}

// RecordPersonnelFollowupDelivery 登记人工核对结果，真实回执按既有规则回写本地。
func (s *Platform) RecordPersonnelFollowupDelivery(ctx context.Context, in *api.PersonnelFollowupDeliveryResult) (*api.PersonnelFollowupDeliveryReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupDeliveryReceipt, error) {
		return w.RecordFollowupDelivery(ctx, in)
	})
}

// ReassignPersonnelFollowup 经办按当前事项及所见版本重新指定责任成员。
func (s *Platform) ReassignPersonnelFollowup(ctx context.Context, in *api.PersonnelFollowupReassign) (*api.PersonnelFollowupReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelFollowupReceipt, error) {
		return w.ReassignFollowup(ctx, in)
	})
}

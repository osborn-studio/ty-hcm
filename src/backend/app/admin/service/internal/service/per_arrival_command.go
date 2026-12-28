// 报到、亲验、消息待核与回读沿用选账、原文校验和日志保护的统一受理。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// ReportPersonnelArrival 登记真实到店，按日跟进由同一命令事务完成。
func (s *Platform) ReportPersonnelArrival(ctx context.Context, in *api.PersonnelArrivalReport) (*api.PersonnelArrivalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalReceipt, error) {
		return w.ReportArrival(ctx, in)
	})
}

// InspectPersonnelArrival 记录本人和证件原件的现场亲验。
func (s *Platform) InspectPersonnelArrival(ctx context.Context, in *api.PersonnelArrivalInspect) (*api.PersonnelArrivalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalReceipt, error) {
		return w.InspectArrival(ctx, in)
	})
}

// RecordPersonnelArrivalMessage 仅有消息时只记来源待核，不算实到。
func (s *Platform) RecordPersonnelArrivalMessage(ctx context.Context, in *api.PersonnelArrivalMessage) (*api.PersonnelArrivalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalReceipt, error) {
		return w.RecordArrivalMessage(ctx, in)
	})
}

// RecordPersonnelArrivalObjection 登记查验对不上或本人异议，单据仍待到岗。
func (s *Platform) RecordPersonnelArrivalObjection(ctx context.Context, in *api.PersonnelArrivalObjection) (*api.PersonnelArrivalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalReceipt, error) {
		return w.RecordArrivalObjection(ctx, in)
	})
}

// VerifyPersonnelArrival 核实或失效只追加事实，不改原消息。
func (s *Platform) VerifyPersonnelArrival(ctx context.Context, in *api.PersonnelArrivalVerify) (*api.PersonnelArrivalReceipt, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalReceipt, error) {
		return w.VerifyArrival(ctx, in)
	})
}

// ReadPersonnelArrival 回读到岗待办上已登记的事实。
func (s *Platform) ReadPersonnelArrival(ctx context.Context, in *api.PersonnelArrivalDetailRequest) (*api.PersonnelArrivalDetailReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalDetailReply, error) {
		return w.ReadArrival(ctx, in)
	})
}

// ArrivalNotices 仅向当前经办返回本单到岗核实提示。
func (s *Platform) ArrivalNotices(ctx context.Context, in *api.PersonnelArrivalDetailRequest) (*api.PersonnelArrivalNoticeList, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.PersonnelArrivalNoticeList, error) {
		return w.ArrivalNotices(ctx, in)
	})
}

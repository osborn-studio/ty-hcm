// 生成的服务端接口的最小实现：只记录被路由器实际命中的 RPC 及其两端消息类型，不含任何业务逻辑。
package server_test

import (
	"context"

	hcm "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/proto"
)

// perRoutesStub 满足生成的 EnterprisePersonnelHTTPServer 接口，每个方法只做一次记录。
type perRoutesStub struct {
	rpc string // 最近一次命中的 RPC 名
	in  string // 该 RPC 收到的请求消息短名
	out string // 该 RPC 返回消息短名
}

// perRoutesHit 记录一次命中：写入 RPC 名与两端消息短名，并原样返回空消息交给生成的处理器编码。
func perRoutesHit[M proto.Message](x *perRoutesStub, rpc string, in proto.Message, out M) M {
	x.rpc, x.in, x.out = rpc, string(in.ProtoReflect().Descriptor().Name()), string(out.ProtoReflect().Descriptor().Name())
	return out
}

// ChangePersonnelApproval 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) ChangePersonnelApproval(_ context.Context, in *hcm.PersonnelApprovalAction) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "ChangePersonnelApproval", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// CreatePersonnelDraft 桩：记录命中并返回空的 PersonnelDraftReply 消息。
func (x *perRoutesStub) CreatePersonnelDraft(_ context.Context, in *hcm.PersonnelDraftRequest) (*hcm.PersonnelDraftReply, error) {
	return perRoutesHit(x, "CreatePersonnelDraft", in, &hcm.PersonnelDraftReply{}), nil
}

// CreatePersonnelExit 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) CreatePersonnelExit(_ context.Context, in *hcm.PersonnelExitRequest) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "CreatePersonnelExit", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// CreatePersonnelExport 桩：记录命中并返回空的 PersonnelExportReply 消息。
func (x *perRoutesStub) CreatePersonnelExport(_ context.Context, in *hcm.PersonnelExportRequest) (*hcm.PersonnelExportReply, error) {
	return perRoutesHit(x, "CreatePersonnelExport", in, &hcm.PersonnelExportReply{}), nil
}

// CreatePersonnelResolution 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) CreatePersonnelResolution(_ context.Context, in *hcm.PersonnelTermRequest) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "CreatePersonnelResolution", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// CreatePersonnelSecondment 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) CreatePersonnelSecondment(_ context.Context, in *hcm.PersonnelTermRequest) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "CreatePersonnelSecondment", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// CreatePersonnelTerm 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) CreatePersonnelTerm(_ context.Context, in *hcm.PersonnelTermRequest) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "CreatePersonnelTerm", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// CreatePersonnelTransfer 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) CreatePersonnelTransfer(_ context.Context, in *hcm.PersonnelTransferRequest) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "CreatePersonnelTransfer", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// DownloadPersonnelExport 桩：记录命中并返回空的 PersonnelImportFileReply 消息。
func (x *perRoutesStub) DownloadPersonnelExport(_ context.Context, in *hcm.PersonnelExportDownloadRequest) (*hcm.PersonnelImportFileReply, error) {
	return perRoutesHit(x, "DownloadPersonnelExport", in, &hcm.PersonnelImportFileReply{}), nil
}

// DownloadPersonnelMaterial 桩：记录命中并返回空的 PersonnelMaterialBody 消息。
func (x *perRoutesStub) DownloadPersonnelMaterial(_ context.Context, in *hcm.PersonnelDownloadRequest) (*hcm.PersonnelMaterialBody, error) {
	return perRoutesHit(x, "DownloadPersonnelMaterial", in, &hcm.PersonnelMaterialBody{}), nil
}

// MatchPersonnel 桩：记录命中并返回空的 PersonnelMatchReply 消息。
func (x *perRoutesStub) MatchPersonnel(_ context.Context, in *hcm.PersonnelMatchRequest) (*hcm.PersonnelMatchReply, error) {
	return perRoutesHit(x, "MatchPersonnel", in, &hcm.PersonnelMatchReply{}), nil
}

// PendingPersonnel 桩：记录命中并返回空的 PersonnelMatchReply 消息。
func (x *perRoutesStub) PendingPersonnel(_ context.Context, in *hcm.PersonnelMatchRequest) (*hcm.PersonnelMatchReply, error) {
	return perRoutesHit(x, "PendingPersonnel", in, &hcm.PersonnelMatchReply{}), nil
}

// PersonnelApprovalDesk 桩：记录命中并返回空的 WorkDesk 消息。
func (x *perRoutesStub) PersonnelApprovalDesk(_ context.Context, in *hcm.DeskQuery) (*hcm.WorkDesk, error) {
	return perRoutesHit(x, "PersonnelApprovalDesk", in, &hcm.WorkDesk{}), nil
}

// PersonnelCapabilities 桩：记录命中并返回空的 PersonnelCapabilitiesReply 消息。
func (x *perRoutesStub) PersonnelCapabilities(_ context.Context, in *hcm.Empty) (*hcm.PersonnelCapabilitiesReply, error) {
	return perRoutesHit(x, "PersonnelCapabilities", in, &hcm.PersonnelCapabilitiesReply{}), nil
}

// PersonnelDetail 桩：记录命中并返回空的 PersonnelRosterReply 消息。
func (x *perRoutesStub) PersonnelDetail(_ context.Context, in *hcm.PersonnelRosterTarget) (*hcm.PersonnelRosterReply, error) {
	return perRoutesHit(x, "PersonnelDetail", in, &hcm.PersonnelRosterReply{}), nil
}

// PersonnelExportProgress 桩：记录命中并返回空的 PersonnelExportReply 消息。
func (x *perRoutesStub) PersonnelExportProgress(_ context.Context, in *hcm.PersonnelExportQuery) (*hcm.PersonnelExportReply, error) {
	return perRoutesHit(x, "PersonnelExportProgress", in, &hcm.PersonnelExportReply{}), nil
}

// PersonnelImportConfirm 桩：记录命中并返回空的 PersonnelImportGroupsReply 消息。
func (x *perRoutesStub) PersonnelImportConfirm(_ context.Context, in *hcm.PersonnelImportConfirmRequest) (*hcm.PersonnelImportGroupsReply, error) {
	return perRoutesHit(x, "PersonnelImportConfirm", in, &hcm.PersonnelImportGroupsReply{}), nil
}

// PersonnelImportGroups 桩：记录命中并返回空的 PersonnelImportGroupsReply 消息。
func (x *perRoutesStub) PersonnelImportGroups(_ context.Context, in *hcm.PersonnelImportBatchRequest) (*hcm.PersonnelImportGroupsReply, error) {
	return perRoutesHit(x, "PersonnelImportGroups", in, &hcm.PersonnelImportGroupsReply{}), nil
}

// PersonnelImportProgress 桩：记录命中并返回空的 PersonnelImportProgressReply 消息。
func (x *perRoutesStub) PersonnelImportProgress(_ context.Context, in *hcm.PersonnelImportQueryRequest) (*hcm.PersonnelImportProgressReply, error) {
	return perRoutesHit(x, "PersonnelImportProgress", in, &hcm.PersonnelImportProgressReply{}), nil
}

// PersonnelImportReport 桩：记录命中并返回空的 PersonnelImportFileReply 消息。
func (x *perRoutesStub) PersonnelImportReport(_ context.Context, in *hcm.PersonnelImportQueryRequest) (*hcm.PersonnelImportFileReply, error) {
	return perRoutesHit(x, "PersonnelImportReport", in, &hcm.PersonnelImportFileReply{}), nil
}

// PersonnelImportSelect 桩：记录命中并返回空的 PersonnelImportSelectionReply 消息。
func (x *perRoutesStub) PersonnelImportSelect(_ context.Context, in *hcm.PersonnelImportSelectRequest) (*hcm.PersonnelImportSelectionReply, error) {
	return perRoutesHit(x, "PersonnelImportSelect", in, &hcm.PersonnelImportSelectionReply{}), nil
}

// PersonnelImportTemplate 桩：记录命中并返回空的 PersonnelImportFileReply 消息。
func (x *perRoutesStub) PersonnelImportTemplate(_ context.Context, in *hcm.PersonnelImportTemplateRequest) (*hcm.PersonnelImportFileReply, error) {
	return perRoutesHit(x, "PersonnelImportTemplate", in, &hcm.PersonnelImportFileReply{}), nil
}

// PersonnelPayrollPreview 桩：记录命中并返回空的 PersonnelPayrollReply 消息。
func (x *perRoutesStub) PersonnelPayrollPreview(_ context.Context, in *hcm.PersonnelPayrollQuery) (*hcm.PersonnelPayrollReply, error) {
	return perRoutesHit(x, "PersonnelPayrollPreview", in, &hcm.PersonnelPayrollReply{}), nil
}

// PersonnelRoster 桩：记录命中并返回空的 PersonnelRosterReply 消息。
func (x *perRoutesStub) PersonnelRoster(_ context.Context, in *hcm.PersonnelRosterQuery) (*hcm.PersonnelRosterReply, error) {
	return perRoutesHit(x, "PersonnelRoster", in, &hcm.PersonnelRosterReply{}), nil
}

// PersonnelRules 桩：记录命中并返回空的 WorkRules 消息。
func (x *perRoutesStub) PersonnelRules(_ context.Context, in *hcm.Empty) (*hcm.WorkRules, error) {
	return perRoutesHit(x, "PersonnelRules", in, &hcm.WorkRules{}), nil
}

// PreviewPersonnelApproval 桩：记录命中并返回空的 PersonnelApprovalReceipt 消息。
func (x *perRoutesStub) PreviewPersonnelApproval(_ context.Context, in *hcm.PersonnelApprovalAction) (*hcm.PersonnelApprovalReceipt, error) {
	return perRoutesHit(x, "PreviewPersonnelApproval", in, &hcm.PersonnelApprovalReceipt{}), nil
}

// PreviewPersonnelDraft 桩：记录命中并返回空的 PersonnelDraftReply 消息。
func (x *perRoutesStub) PreviewPersonnelDraft(_ context.Context, in *hcm.PersonnelDraftRequest) (*hcm.PersonnelDraftReply, error) {
	return perRoutesHit(x, "PreviewPersonnelDraft", in, &hcm.PersonnelDraftReply{}), nil
}

// PublishPersonnelExitRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelExitRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelExitRule", in, &hcm.FixedRule{}), nil
}

// PublishPersonnelHistoryRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelHistoryRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelHistoryRule", in, &hcm.FixedRule{}), nil
}

// PublishPersonnelResolutionRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelResolutionRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelResolutionRule", in, &hcm.FixedRule{}), nil
}

// PublishPersonnelRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelRule", in, &hcm.FixedRule{}), nil
}

// PublishPersonnelSecondmentRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelSecondmentRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelSecondmentRule", in, &hcm.FixedRule{}), nil
}

// PublishPersonnelTermRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelTermRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelTermRule", in, &hcm.FixedRule{}), nil
}

// PublishPersonnelTransferRule 桩：记录命中并返回空的 FixedRule 消息。
func (x *perRoutesStub) PublishPersonnelTransferRule(_ context.Context, in *hcm.PersonnelRuleRequest) (*hcm.FixedRule, error) {
	return perRoutesHit(x, "PublishPersonnelTransferRule", in, &hcm.FixedRule{}), nil
}

// ReadPersonnelDraft 桩：记录命中并返回空的 PersonnelDraftReply 消息。
func (x *perRoutesStub) ReadPersonnelDraft(_ context.Context, in *hcm.PersonnelDraftRequest) (*hcm.PersonnelDraftReply, error) {
	return perRoutesHit(x, "ReadPersonnelDraft", in, &hcm.PersonnelDraftReply{}), nil
}

// SavePersonnelDraft 桩：记录命中并返回空的 PersonnelDraftReply 消息。
func (x *perRoutesStub) SavePersonnelDraft(_ context.Context, in *hcm.PersonnelDraftRequest) (*hcm.PersonnelDraftReply, error) {
	return perRoutesHit(x, "SavePersonnelDraft", in, &hcm.PersonnelDraftReply{}), nil
}

// SavePersonnelNote 桩：记录命中并返回空的 PersonnelRosterItem 消息。
func (x *perRoutesStub) SavePersonnelNote(_ context.Context, in *hcm.PersonnelNoteRequest) (*hcm.PersonnelRosterItem, error) {
	return perRoutesHit(x, "SavePersonnelNote", in, &hcm.PersonnelRosterItem{}), nil
}

// UploadPersonnelImport 桩：记录命中并返回空的 PersonnelImportProgressReply 消息。
func (x *perRoutesStub) UploadPersonnelImport(_ context.Context, in *hcm.PersonnelImportPartRequest) (*hcm.PersonnelImportProgressReply, error) {
	return perRoutesHit(x, "UploadPersonnelImport", in, &hcm.PersonnelImportProgressReply{}), nil
}

// UploadPersonnelMaterial 桩：记录命中并返回空的 PersonnelDraftReply 消息。
func (x *perRoutesStub) UploadPersonnelMaterial(_ context.Context, in *hcm.PersonnelUploadRequest) (*hcm.PersonnelDraftReply, error) {
	return perRoutesHit(x, "UploadPersonnelMaterial", in, &hcm.PersonnelDraftReply{}), nil
}

// VoidPersonnelDraft 桩：记录命中并返回空的 PersonnelDraftReply 消息。
func (x *perRoutesStub) VoidPersonnelDraft(_ context.Context, in *hcm.PersonnelDraftRequest) (*hcm.PersonnelDraftReply, error) {
	return perRoutesHit(x, "VoidPersonnelDraft", in, &hcm.PersonnelDraftReply{}), nil
}

// 独立回查服务只接收一份带原请求号的已受理业务请求。
package service

import (
	"context"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"google.golang.org/protobuf/proto"
)

// ReadLegacyReceipt 直接旧入口保持停用。此方法只能在原权限内查证已提交记录。
func (s *Platform) ReadLegacyReceipt(ctx context.Context, q *api.PersonnelLegacyQuery) (*api.PersonnelLegacyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.PersonnelLegacyReceipt, error) {
		if !oneLegacyRequest(q) {
			return nil, directory.ErrInvalid
		}
		op := "/admin.service.v1.EnterprisePersonnel/" + q.Operation
		if q.Draft != nil {
			return lookupDraft(ctx, w, op, q.Draft)
		}
		// 规则回执按已验证的服务动作映射表单，不能回退到其他业务域。
		if q.Rule != nil {
			return w.LegacyRuleReceipt(ctx, q.Rule, legacyForm(op))
		}
		change, err := oldTerm(op, legacyTermMessage(q))
		if err != nil {
			return nil, err
		}
		return w.LegacyTermReceipt(ctx, change.request, change.transfer)
	})
}

// oneLegacyRequest 拒绝空查询、混合请求和无方法名的回查。
func oneLegacyRequest(q *api.PersonnelLegacyQuery) bool {
	var n int
	for _, present := range []bool{q.Draft != nil, q.Rule != nil, q.Term != nil, q.Transfer != nil, q.Exit != nil} {
		if present {
			n++
		}
	}
	return q.Operation != "" && n == 1
}

// legacyTermMessage 取完整的未经更改的旧消息。
func legacyTermMessage(q *api.PersonnelLegacyQuery) proto.Message {
	if q.Transfer != nil {
		return q.Transfer
	}
	if q.Exit != nil {
		return q.Exit
	}
	return q.Term
}

// lookupDraft 旧预览与查重无命令，不能借其他受理键查询。
func lookupDraft(ctx context.Context, w directory.Workflow, op string, q *api.PersonnelDraftRequest) (*api.PersonnelLegacyReceipt, error) {
	actions := map[string]string{
		admin.OperationEnterprisePersonnelCreatePersonnelDraft: "CREATE",
		admin.OperationEnterprisePersonnelSavePersonnelDraft:   "SAVE",
		admin.OperationEnterprisePersonnelVoidPersonnelDraft:   "VOID",
	}
	action := actions[op]
	if action == "" || !validDraftInput(q, action) {
		return nil, directory.ErrInvalid
	}
	a := directory.SelfAccess{User: w.User, Store: w.Editor.Access}
	return a.LegacyDraftReceipt(ctx, q, action)
}

// legacyForm 原表单不可借同一业务的其他审批规则扩大资格。
func legacyForm(op string) string {
	return map[string]string{
		admin.OperationEnterprisePersonnelPublishPersonnelRule:           "entry",
		admin.OperationEnterprisePersonnelPublishPersonnelHistoryRule:    "history",
		admin.OperationEnterprisePersonnelPublishPersonnelTermRule:       "term",
		admin.OperationEnterprisePersonnelPublishPersonnelSecondmentRule: "secondment",
		admin.OperationEnterprisePersonnelPublishPersonnelResolutionRule: "resolution",
		admin.OperationEnterprisePersonnelPublishPersonnelTransferRule:   "transfer",
		admin.OperationEnterprisePersonnelPublishPersonnelExitRule:       "exit",
	}[op]
}

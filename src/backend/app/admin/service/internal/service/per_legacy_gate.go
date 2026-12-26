// 旧入口随新流程整批切换。配置只在创建服务时读取，不受请求头或客户端版本控制。
package service

import (
	"context"
	"os"

	"github.com/go-kratos/kratos/v2/transport"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"slices"
)

// legacyOff 只有显式的进程配置 1 才切换。
func legacyOff() bool { return os.Getenv("PLAT_PER_LEGACY_DISABLED") == "1" }

// disabledAfter 先保留原验权错误，只有本来有权的请求才告知停用。
func disabledAfter(err error) error {
	if err != nil {
		return approvalError(err)
	}
	return personnelFailure(directory.ErrLegacyDisabled)
}

// legacyAdmission 旧发布及五种异动方法在真实服务绑定处截断，不能调用原受理。
func legacyAdmission(ctx context.Context, w directory.Workflow, in proto.Message) error {
	switch q := in.(type) {
	case *api.PersonnelApprovalAction:
		return legacySettlement(ctx, w, q)
	case *api.PersonnelRuleRequest:
		return disabledAfter(w.LegacyRuleAccess(ctx, q))
	case *api.PersonnelTermRequest, *api.PersonnelTransferRequest, *api.PersonnelExitRequest:
		tr, ok := transport.FromServerContext(ctx)
		if !ok {
			return personnelFailure(roles.ErrForbidden)
		}
		change, err := oldTerm(tr.Operation(), q)
		if err != nil {
			return approvalError(err)
		}
		return disabledAfter(w.LegacyTermAccess(ctx, change.request, change.transfer))
	}
	return nil
}

// legacyChange 调动接手须另查原单，不能混入普通建单。
type legacyChange struct {
	request  *api.PersonnelTermRequest     // 原写路径用于规范摘要的请求
	transfer *api.PersonnelTransferRequest // 原调动请求及接手编号
}

// oldTerm 动作固定到真实生成的方法，禁止以更宽松的表单资格试探其他动作。
func oldTerm(op string, input proto.Message) (legacyChange, error) {
	switch q := input.(type) {
	case *api.PersonnelTransferRequest:
		if op == admin.OperationEnterprisePersonnelCreatePersonnelTransfer {
			term := &api.PersonnelTermRequest{Axis: "TRANSFER", SourceKey: q.SourceKey, SourceVersion: q.SourceVersion, RequestId: q.RequestId, ObjectId: q.ObjectId, EffectiveOn: q.EffectiveOn}
			return legacyChange{term, q}, nil
		}
	case *api.PersonnelExitRequest:
		span, err := per.BusinessPeriod(q.LastDay, q.LastDay)
		if op == admin.OperationEnterprisePersonnelCreatePersonnelExit && err == nil {
			term := &api.PersonnelTermRequest{Axis: "EXIT", SourceKey: q.SourceKey, SourceVersion: q.SourceVersion, RequestId: q.RequestId, ObjectId: q.ObjectId, EffectiveOn: span.Until}
			return legacyChange{request: term}, nil
		}
	case *api.PersonnelTermRequest:
		if legacyAxis(op, q.Axis) {
			return legacyChange{request: q}, nil
		}
	}
	return legacyChange{}, directory.ErrInvalid
}

// legacyAxis 同一消息由三个独立路由复用，轴不能互换。
func legacyAxis(op, axis string) bool {
	switch op {
	case admin.OperationEnterprisePersonnelCreatePersonnelTerm:
		return axis == "STATUS" || axis == "GRADE" || axis == "PAY_BASIS"
	case admin.OperationEnterprisePersonnelCreatePersonnelSecondment:
		return axis == "SECONDMENT" || axis == "PART_TIME"
	case admin.OperationEnterprisePersonnelCreatePersonnelResolution:
		return axis == "RESOLUTION"
	}
	return false
}

// legacySettlement 旧批准只按冻结指令完成、查证、独立终止，审批中只允许原提交人撤回。
func legacySettlement(ctx context.Context, w directory.Workflow, q *api.PersonnelApprovalAction) error {
	if legacyClosing(q.Action) {
		return nil
	}
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return personnelFailure(roles.ErrForbidden)
	}
	write := tr.Operation() == admin.OperationEnterprisePersonnelChangePersonnelApproval
	return disabledAfter(w.LegacyApprovalAccess(ctx, q, write))
}

// legacyClosing 处置资格、冻结依据、未知状态及是否可撤回仍由原事务逐一核对。
func legacyClosing(action string) bool {
	switch action {
	case "WITHDRAW", "DISPATCH", "CHECK", "TERMINATE":
		return true
	}
	return false
}

// closingActions 工作台只展示服务端仍能办理的收尾动作。
func closingActions(page *api.WorkDesk) {
	for _, item := range page.Items {
		item.Actions = slices.DeleteFunc(item.Actions, func(action string) bool { return !legacyClosing(action) })
	}
}

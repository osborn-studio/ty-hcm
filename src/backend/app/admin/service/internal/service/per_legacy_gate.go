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
	case *api.PersonnelRuleRequest:
		return disabledAfter(w.LegacyRuleAccess(ctx, q))
	case *api.PersonnelTermRequest, *api.PersonnelTransferRequest, *api.PersonnelExitRequest:
		tr, ok := transport.FromServerContext(ctx)
		if !ok {
			return personnelFailure(roles.ErrForbidden)
		}
		// 异动请求必须由实际服务方法决定动作，不能借用客户端指定的表单。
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
		// 离职单须先验证最后工作日和业务期间，再构造内部异动命令。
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

// legacyClosing 处置资格、冻结依据、未知状态及是否可撤回仍由原事务逐一核对。
func legacyClosing(action string) bool {
	switch action {
	case "WITHDRAW", "DISPATCH", "CHECK", "TERMINATE":
		return true
	}
	return false
}

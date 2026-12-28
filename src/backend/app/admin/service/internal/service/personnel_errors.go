// 人员接口对外只发布业务分类和跟踪号。
package service

import (
	"crypto/rand"
	"errors"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// errPERBusy 表示同时进行的人员授权核验已达上限。
var errPERBusy = errors.New("人员授权核验繁忙")

// personnelFailure 为直接调用保留跟踪号，HTTP 传输层使用本次请求的统一跟踪号。
func personnelFailure(err error) error {
	e := personnelStatus(err)
	trace := rand.Text()
	return e.WithMetadata(map[string]string{"traceId": trace})
}

// personnelStatus 按处理方式区分登录、越权、状态和依赖问题。
func personnelStatus(err error) *kerr.Error {
	switch {
	case errors.Is(err, directory.ErrExitRecheck):
		return kerr.Conflict("PER_CONFLICT", "请当前经办人在原申请补记最新核查结果后再审批。")
	case errors.Is(err, perstore.ErrDutyMissing):
		return kerr.Conflict("PER_CONFLICT", perstore.ErrDutyMissing.Error())
	// 手机号资料缺失与读取越权需要不同处置。
	case errors.Is(err, directory.ErrDailyPhoneMissing):
		return kerr.Conflict("PER_CONFLICT", "所选员工中有人未登记手机号，请取消手机号列或缩小范围。")
	case errors.Is(err, directory.ErrDailyPhoneScope):
		return kerr.Forbidden("PER_FORBIDDEN", "所选范围不能完整导出手机号，请取消手机号列或缩小范围。")
	// 离职补核由经办办理，审批人只接收暂停原因。
	case errors.Is(err, directory.ErrExitInventory):
		return kerr.Conflict("PER_CONFLICT", "请先完成本企业授权来源清点验收，再办理离职。")
	case errors.Is(err, flow.ErrMissingReceiptStep):
		return kerr.Conflict("PER_CONFLICT", "跨店办理缺少接收店确认，请重新发布审批规则。")
	case errors.Is(err, flow.ErrRepublishPersonnel):
		return kerr.Conflict("PER_CONFLICT", "原审批步骤已停用，请重新发布审批规则。")
	case errors.Is(err, directory.ErrLegacyDisabled):
		return kerr.Conflict("PER_LEGACY_DISABLED", "旧入口已停用，请使用新流程。已受理请求可按原请求号回查。")
	default:
		return personnelAccessStatus(err)
	}
}

// personnelAccessStatus 不把未配置的内部依赖归为无权或不存在。
func personnelAccessStatus(err error) *kerr.Error {
	switch {
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("PER_INVALID", "请检查请求参数")
	case errors.Is(err, identity.ErrUnauthenticated):
		return kerr.Unauthorized("SESSION_INVALID", "请重新登录")
	case errors.Is(err, roles.ErrForbidden), errors.Is(err, identity.ErrBookForbidden):
		return kerr.Forbidden("PER_FORBIDDEN", "当前账套无此权限")
	// 记录不存在和版本冲突分别允许重新查询、重新核对。
	case errors.Is(err, roles.ErrNotFound), errors.Is(err, identity.ErrEntryHidden):
		return kerr.NotFound("PER_NOT_FOUND", "未找到可访问记录")
	case errors.Is(err, roles.ErrConflict):
		return kerr.Conflict("PER_CONFLICT", "状态已变化，请重新核对")
	case errors.Is(err, errPERBusy):
		return kerr.New(429, "PER_BUSY", "请求较多，请稍后重试")
	default:
		return kerr.New(503, "PER_UNAVAILABLE", "人员服务暂不可用")
	}
}

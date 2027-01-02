// 人员接口对外只发布业务分类和跟踪号。
package service

import (
	"crypto/rand"
	"errors"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data"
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

// errEntryDocument 不回显未核的证件类型和号码。
var errEntryDocument = errors.New("证件类型尚未配置核验规则或号码不符合规则，请核对后联系 HR")

// personnelStatus 按处理方式区分登录、越权、状态和依赖问题。
func personnelStatus(err error) *kerr.Error {
	if errors.Is(err, directory.ErrOldStaffDenied) {
		return kerr.Forbidden("PER_FORBIDDEN", directory.ErrOldStaffDenied.Error())
	}
	for _, cause := range []error{directory.ErrOldStaffChanged, directory.ErrOldStaffRead, directory.ErrOldStaffPending, directory.ErrOldStaffTaken} {
		if errors.Is(err, cause) {
			return kerr.Conflict("PER_CONFLICT", cause.Error())
		}
	}
	var missing MissingEntryFields
	if errors.As(err, &missing) {
		return kerr.BadRequest("PER_INVALID", missing.message())
	}
	// 只投影发单时已按当前身份裁剪的冲突提示。
	var conflict perstore.EntryConflict
	if errors.As(err, &conflict) {
		return kerr.Conflict("PER_CONFLICT", conflict.Error())
	}
	return personnelStepStatus(err)
}

// personnelStepStatus 仅给出本次授权范围内可操作的下一步。
func personnelStepStatus(err error) *kerr.Error {
	var shortage directory.DateShortage
	switch {
	case errors.As(err, &shortage):
		return kerr.Conflict("PER_ENTRY_CAPACITY", shortage.Error())
	case errors.Is(err, directory.ErrNameRecheck):
		return kerr.Conflict("PER_NAME_RECHECK", "请先由另一位有权人员核对同名员工。")
	// 到岗确认人不一定认识经办人，只说明授权失效和找谁续，不写姓名。
	case errors.Is(err, directory.ErrEntryOwnerLapsed):
		return kerr.Conflict("PER_ENTRY_OWNER_LAPSED", "原经办人的入职办理授权已过期或被收回，请联系系统管理员续上后再办理。")
	}
	return personnelWorkflowStatus(err)
}

// personnelWorkflowStatus 先处理可说明的本人资料和流程错误，再交给通用状态映射。
func personnelWorkflowStatus(err error) *kerr.Error {
	var conflict directory.MatterConflict
	switch {
	case errors.Is(err, data.ErrDifferentCards):
		return kerr.Conflict("PER_RECORD_CARD_MISMATCH", "两份档案的在用工资卡不同，请先按换卡流程核对。")
	case errors.Is(err, data.ErrDifferentDocumentOwner):
		return kerr.Conflict("PER_DOCUMENT_DUPLICATE", "该证件已登记在其他档案，请先核实人员归属。")
	// 页面看不到完整旧号码，要把没有变化说清楚，不能当成资料已被别人改过。
	case errors.Is(err, data.ErrSameNumber):
		return kerr.Conflict("PER_NUMBER_UNCHANGED", "新号码和现在用的一样，不用更换。请核对后重新填写。")
	case errors.Is(err, directory.ErrPageChanged):
		return kerr.Conflict("PER_CONFLICT", directory.ErrPageChanged.Error())
	case errors.As(err, &conflict):
		return kerr.Conflict("PER_CONFLICT", conflict.Message())
	// 经办人可在原单修正的冲突要保留办理提示，避免重复建单。
	case errors.Is(err, directory.ErrEntryCompanyChange):
		return kerr.Conflict("PER_ENTRY_COMPANY_CHANGE", directory.ErrEntryCompanyChange.Error())
	case errors.Is(err, directory.ErrExitRecheck):
		return kerr.Conflict("PER_EXIT_RECHECK", "请当前经办人在原申请补记最新核查结果后再审批。")
	case errors.Is(err, perstore.ErrDutyMissing):
		return kerr.Conflict("PER_CONFLICT", perstore.ErrDutyMissing.Error())
	}
	return personnelDocumentStatus(err)
}

// personnelDocumentStatus 分开处理证件、换卡及导出所需资料的错误。
func personnelDocumentStatus(err error) *kerr.Error {
	switch {
	case errors.Is(err, errEntryDocument):
		return kerr.BadRequest("PER_INVALID", errEntryDocument.Error())
	case errors.Is(err, data.ErrCardSlot):
		return kerr.Conflict("PER_CONFLICT", "换卡照片从第 1 版开始，换照请沿用原序号并将版号加一。")
	case errors.Is(err, data.ErrCardReattach):
		return kerr.Conflict("PER_CONFLICT", "换卡照片与当前申请不一致，请按当前办理依据重新归单。")
	case errors.Is(err, data.ErrCardChecker):
		return kerr.Conflict("PER_CONFLICT", "没有合格的核对人，请为其他人员补齐全部在职范围和原照核对权限后重试。")
	// 导出时区分未登记手机号与超出可见范围。
	case errors.Is(err, directory.ErrDailyPhoneMissing):
		return kerr.Conflict("PER_CONFLICT", "所选员工中有人未登记手机号，请取消手机号列或缩小范围。")
	case errors.Is(err, directory.ErrDailyPhoneScope):
		return kerr.Forbidden("PER_FORBIDDEN", "所选范围不能完整导出手机号，请取消手机号列或缩小范围。")
	// 清点未验收时给出离职受理前置条件。
	case errors.Is(err, directory.ErrExitInventory):
		return kerr.Conflict("PER_CONFLICT", "请先完成本企业授权来源清点验收，再办理离职。")
	}
	return personnelApprovalStatus(err)
}

// personnelApprovalStatus 按审批配置、同名核对和旧入口区分处理提示。
func personnelApprovalStatus(err error) *kerr.Error {
	switch {
	// 审批配置变动需要重新发布，不能用同一旧规则重试。
	case errors.Is(err, flow.ErrMissingReceiptStep):
		return kerr.Conflict("PER_CONFLICT", "跨店办理缺少接收店确认，请重新发布审批规则。")
	case errors.Is(err, flow.ErrRepublishPersonnel):
		return kerr.Conflict("PER_CONFLICT", "原审批步骤已停用，请重新发布审批规则。")
	// 账号争议只显示处理方式，不透露任何一方的身份。
	case errors.Is(err, directory.ErrOwnershipChanged):
		return kerr.Conflict("PER_CONFLICT", directory.ErrOwnershipChanged.Error())
	// 仅经办入口返回补人提示，不向员工披露候选状态。
	case errors.Is(err, directory.ErrNameReviewersMissing):
		return kerr.Conflict("PER_CONFLICT", "没有合格的同名核对人，请补人后重试。")
	// 停用的旧入口仍保留原请求号查验提示。
	case errors.Is(err, directory.ErrLegacyDisabled):
		return kerr.Conflict("PER_LEGACY_DISABLED", "旧入口已停用，请使用新流程。已受理请求可按原请求号回查。")
	default:
		return personnelAccessStatus(err)
	}
}

// personnelAccessStatus 不把未配置的内部依赖归为无权或不存在。
func personnelAccessStatus(err error) *kerr.Error {
	// 账号问题先按登录、输入和范围区分。
	if e := accountStatus(err); e != nil {
		return e
	}
	switch {
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("PER_INVALID", "请检查请求参数")
	case errors.Is(err, identity.ErrUnauthenticated):
		return kerr.Unauthorized("SESSION_INVALID", "请重新登录")
	case errors.Is(err, roles.ErrForbidden), errors.Is(err, identity.ErrBookForbidden), errors.Is(err, accountwrite.ErrForbidden):
		return kerr.Forbidden("PER_FORBIDDEN", "当前账套无此权限")
	default:
		return personnelRecordStatus(err)
	}
}

// personnelRecordStatus 记录不存在和版本冲突分别允许重新查询、重新核对。
func personnelRecordStatus(err error) *kerr.Error {
	switch {
	// 本人的单已取消要先于不可见判断，否则后到的写入会被说成找不到。
	case errors.Is(err, identity.ErrEntryClosed):
		return kerr.Conflict("PER_CONFLICT", "状态已变化，请重新核对")
	case errors.Is(err, roles.ErrNotFound), errors.Is(err, identity.ErrEntryHidden):
		return kerr.NotFound("PER_NOT_FOUND", "未找到可访问记录")
	case errors.Is(err, errSelfVersion), errors.Is(err, errSelfInReview):
		return kerr.Conflict("PER_CONFLICT", err.Error())
	case errors.Is(err, roles.ErrConflict):
		return kerr.Conflict("PER_CONFLICT", "状态已变化，请重新核对")
	case errors.Is(err, errPERBusy):
		return kerr.New(429, "PER_BUSY", "请求较多，请稍后重试")
	default:
		return kerr.New(503, "PER_UNAVAILABLE", "人员服务暂不可用")
	}
}

// accountStatus 账号重名、输入和范围分别给出可操作原因。
func accountStatus(err error) *kerr.Error {
	switch {
	case errors.Is(err, accountwrite.ErrConflict):
		return kerr.Conflict("PER_LOGIN_CONFLICT", "登录名重复或账号状态已变化，请更换登录名后重试")
	case errors.Is(err, accountwrite.ErrInvalid):
		return kerr.BadRequest("PER_INVALID", "请检查账号和登记信息")
	case errors.Is(err, accountwrite.ErrForbidden):
		return kerr.Forbidden("PER_FORBIDDEN", "当前账套无此权限")
	default:
		return nil
	}
}

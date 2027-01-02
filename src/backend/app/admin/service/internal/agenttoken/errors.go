// Package agenttoken 签发、核对和撤销 AI 工具用的个人令牌，以及终端给短码、本人在网页允许的登录。
// 令牌、取令牌的凭据和完整短码都不进日志、业务记录和数据库。
package agenttoken

import (
	"errors"
	"net/http"
	"time"

	"go-wind-admin/app/admin/service/internal/agentaccess"
)

// 网页六个接口的拒绝原因。文字即日志中的原因，给本人看的说法由服务层统一换。
var (
	ErrDisabled  = errors.New("disabled")   // 总开关没开。
	ErrCode      = errors.New("code")       // 短码不存在、过期或已处理，不区分。
	ErrEntryOnly = errors.New("entry-only") // 入职专用账号还没有正式入职。
	ErrScopes    = errors.New("scopes")     // 所选的范围或账套已经没有了。
	ErrLimit     = errors.New("limit")      // 已有五个有效的登录。
	ErrMissing   = errors.New("missing")    // 要撤销的不存在，或不属于这个账号。
	ErrReason    = errors.New("reason")     // 管理员没有写原因或过长。
	ErrInvalid   = errors.New("invalid")    // 提交的内容不合规。
	ErrConflict  = errors.New("conflict")   // 同一个编号换了内容。
)

// LimitedError 短码输错太多次。
type LimitedError struct {
	Wait time.Duration // 还要等多久
}

// Error 只写原因，不写账号。
func (*LimitedError) Error() string { return "guess" }

// 取令牌时的 403。分别说明原因，本人才知道下一步。
var (
	errDenied  = refusal("本人拒绝了这次登录", "需要时请重新发起登录")
	errAccount = refusal("允许以后，账号、口令或对应的员工变过", "请本人重新登录 HRM，再重新发起登录")
	errScopes  = refusal("允许以后，所选的范围或账套已经没有权限", "请重新发起登录，只选现在有的权限")
	errTaken   = refusal("已经有 5 个有效的登录", "请本人在 HRM 网页的「AI 工具」里撤销一个，再重新发起登录")
)

// refusal 一条 403 说明。
func refusal(message, hint string) *agentaccess.Fault {
	return &agentaccess.Fault{Status: http.StatusForbidden, Code: agentaccess.ErrScope.Code, Message: message, Hint: hint}
}

// busy 太频繁，写明还要等几秒。
func busy(seconds int) *agentaccess.Fault {
	out := *agentaccess.ErrBusy
	out.RetryAfter = max(seconds, 1)
	return &out
}

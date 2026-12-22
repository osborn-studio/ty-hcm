// 人员接口对外只发布业务分类和跟踪号。
package service

import (
	"crypto/rand"
	"errors"
	"log"

	kerr "github.com/go-kratos/kratos/v2/errors"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// errPERBusy 表示同时进行的人员授权核验已达上限。
var errPERBusy = errors.New("人员授权核验繁忙")

// personnelFailure 只记录错误类型和跟踪号，不能记录原始请求、登录凭据与人员内容。
func personnelFailure(err error) error {
	e := personnelStatus(err)
	trace := rand.Text()
	log.Printf("PER error=%s trace=%s cause=%T", e.Reason, trace, err)
	return e.WithMetadata(map[string]string{"traceId": trace})
}

// personnelStatus 按处理方式区分登录、越权、状态和依赖问题。
func personnelStatus(err error) *kerr.Error {
	switch {
	case errors.Is(err, roles.ErrInvalid):
		return kerr.BadRequest("PER_INVALID", "请检查请求参数")
	case errors.Is(err, identity.ErrUnauthenticated):
		return kerr.Unauthorized("SESSION_INVALID", "请重新登录")
	case errors.Is(err, roles.ErrForbidden), errors.Is(err, identity.ErrBookForbidden):
		return kerr.Forbidden("PER_FORBIDDEN", "当前账套无此权限")
	// 记录不存在和版本冲突分别允许重新查询、重新核对。
	case errors.Is(err, roles.ErrNotFound):
		return kerr.NotFound("PER_NOT_FOUND", "未找到可访问记录")
	case errors.Is(err, roles.ErrConflict):
		return kerr.Conflict("PER_CONFLICT", "状态已变化，请重新核对")
	case errors.Is(err, errPERBusy):
		return kerr.New(429, "PER_BUSY", "请求较多，请稍后重试")
	default:
		return kerr.New(503, "PER_UNAVAILABLE", "人员服务暂不可用")
	}
}

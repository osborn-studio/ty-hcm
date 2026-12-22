// 受理前拒绝不完整、失效、未核准的管理范围，不产生匿名客户或无期限账号。
package provision

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/loginname"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 仅向开通人返回需要重新核对的环节，不包含任何客户或账号信息。
var errTreeReview = fmt.Errorf("请核对组织树和批准的根编号，%w", ErrReview)
var errAdminReview = fmt.Errorf("请核对首管登录资格，%w", ErrReview)

// validText 资料首尾不含空格，控制字符不进入审批或回执。
func validText(s string, limit int) bool {
	return s != "" && s == strings.TrimSpace(s) && utf8.ValidString(s) &&
		utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}

// valid 核准记录只承认明确的客户类型、时区和首管核验来源。
func (in Input) valid() bool {
	_, err := time.LoadLocation(in.TimeZone)
	return err == nil && validText(in.TimeZone, 64) && in.TimeZone != "Local" &&
		(in.Kind == "SINGLE" || in.Kind == "GROUP") && validText(in.CustomerKey, 64) && validText(in.Name, 120) &&
		validText(in.BookName, 120) && validText(in.BookCode, 64) && validText(in.Operator, 100) &&
		validText(in.RequestKey, 128) && validText(in.Evidence, 500) && in.adminValid()
}

// adminValid 已有首管不准通过开通流程重设凭据或重新授予期限。
func (in Input) adminValid() bool {
	if !loginname.Valid(in.Username) || !validText(in.Username, 128) || !validText(in.AdminName, 64) || !validText(in.PersonKey, 64) {
		return false
	}
	if in.InitialBookID != 0 {
		return in.InitialBookID > 0 && in.AdminUserID != 0 && in.TenantID != 0 && in.Password == "" && in.From.IsZero() && in.Until.IsZero()
	}
	return in.AdminUserID == 0 && (in.TenantID != 0 || in.RootOrgID == 0) && !in.From.IsZero() && in.From.Before(in.Until)
}

// validNew 仅新建账号要求初始口令和立即生效的管理期限。
func (s *opening) validNew() bool {
	in := s.in
	if in.InitialBookID != 0 {
		return true
	}
	return !in.From.After(s.now) && in.Until.After(s.now) && len(in.Password) >= 12 && len(in.Password) <= 72 &&
		strings.TrimSpace(in.Password) != ""
}

// classify 不向命令输出原申请内容或数据库报错，明确区分待核与可重试。
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrInvalid), errors.Is(err, adminseed.ErrInvalid):
		return ErrInvalid
	case errors.Is(err, errTreeReview), errors.Is(err, errAdminReview):
		return err
	case errors.Is(err, ErrReview), errors.Is(err, adminseed.ErrConflict), errors.Is(err, adminseed.ErrForbidden),
		errors.Is(err, roles.ErrConflict), ent.IsConstraintError(err), ent.IsNotFound(err), ent.IsNotSingular(err):
		return ErrReview
	default:
		return ErrUnavailable
	}
}

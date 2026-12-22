// 成员写入受控输入的前置校验。
package memberwrite

import (
	"math"
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// validateInput 在查询和写入前拒绝明显非法或含义歧义的输入。
func validateInput(tx *ent.Tx, in Input) error {
	// 空事务及主体标识不能进入持久化流程。
	if tx == nil || !validCommon(in) {
		return roles.ErrInvalid
	}
	// 撤销不接受新范围，其余旧授权字段由查询结果决定。
	if in.Revoke {
		return validRevoke(in)
	}
	return validAssignment(in)
}

// validCommon 核对企业、账套、成员、角色、操作者和办理时刻。
func validCommon(in Input) bool {
	return platformID(in.TenantID) && in.BookID > 0 && platformID(in.RoleID) &&
		platformID(in.MembershipID) && platformID(in.ActorID) && !in.At.IsZero()
}

// platformID 核对可安全映射为平台 uint32 的正整数标识。
func platformID(id int64) bool {
	return id > 0 && id <= math.MaxUint32
}

// validRevoke 禁止撤销请求同时携带会被静默忽略的新范围。
func validRevoke(in Input) error {
	if len(in.Scopes) != 0 {
		return roles.ErrInvalid
	}
	return nil
}

// validAssignment 核对新分配的绑定、半开时段、依据和全部分范围。
func validAssignment(in Input) error {
	// 截止必须晚于开始，且新记录不能在办理时已经到期。
	if in.BindingID <= 0 || in.From.IsZero() || !in.From.Before(in.Until) || !in.Until.After(in.At) ||
		!validText(in.Reason, 500) {
		return roles.ErrInvalid
	}
	// 范围只在内存校验，不循环访问数据库。
	for _, scope := range in.Scopes {
		if !validScope(scope) {
			return roles.ErrInvalid
		}
	}
	return nil
}

// validScope 核对授权修订、范围文本、可选工资组和业务日期闭区间。
func validScope(scope Scope) bool {
	return scope.GrantID > 0 && validText(scope.Kind, 24) && validText(scope.Key, 64) &&
		validText(scope.Source, 64) && utf8.RuneCountInString(scope.Group) <= 64 &&
		!scope.DateFrom.IsZero() && !scope.DateTo.IsZero() && !scope.DateFrom.After(scope.DateTo)
}

// validText 同时校验非空白必填和数据库字符上限。
func validText(value string, limit int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= limit
}

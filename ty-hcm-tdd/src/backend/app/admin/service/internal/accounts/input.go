// Package accounts 复核管理员账号办理范围，维护预览、受理与追溯。
package accounts

import (
	"errors"
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/loginname"
)

// 对外只给业务分类，不暴露凭据、目录位置与底层约束。
var (
	ErrDirectory = errors.New("人员核准目录不可用")
	ErrInvalid   = errors.New("账号输入不合法")
	ErrConflict  = errors.New("状态已变化或预览失效")
	ErrLastAdmin = errors.New("变更将导致管理时段空缺")
	ErrNotFound  = errors.New("账号不存在或不可见")
	ErrForbidden = errors.New("无权管理账号")
)

// Change 不包含口令，避免意外持久化。
type Change struct {
	ID              uint32 // 待办账号
	ExpectedVersion int64  // 原身份版本
	Action          string // 办理类型
	RequestKey      string // 重试键
	Reason          string // 办理原因
	Username        string // 新账号登录名
	Realname        string // 新账号姓名
	PersonKey       string // 待核验的人员
}

// textOK 与平台字段边界一致，拒绝空白和数据库不能保存的字符。
func textOK(s string, n int) bool {
	return s != "" && strings.TrimSpace(s) == s && !strings.ContainsRune(s, 0) && utf8.ValidString(s) && utf8.RuneCountInString(s) <= n
}

// valid 拒绝把开户、绑定字段夹带到其他操作。
func (c Change) valid(secret bool) bool {
	if !requestOK(c.RequestKey) || !textOK(c.Reason, 500) {
		return false
	}
	if c.Action == "CREATE" {
		return c.ID == 0 && c.ExpectedVersion == 0 && secret && loginname.Valid(c.Username) && textOK(c.Username, 128) && textOK(c.Realname, 64) && c.PersonKey == ""
	}
	if c.ID == 0 || c.ExpectedVersion < 1 || secret || c.Username != "" || c.Realname != "" {
		return false
	}
	switch c.Action {
	case "BIND", "REBIND":
		return textOK(c.PersonKey, 64)
	case "ENABLE", "DISABLE", "UNBIND":
		return c.PersonKey == ""
	default:
		return false
	}
}

// requestOK 与受理表的可打印 ASCII 约束保持一致。
func requestOK(s string) bool {
	if len(s) < 1 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

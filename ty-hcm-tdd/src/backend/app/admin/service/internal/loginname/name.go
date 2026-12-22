// Package loginname 统一平台账号初始化与登录时允许的用户名。
package loginname

import "strings"

// Valid 按登录原文精确匹配，长度与 HTTP 入口统一按字节计。
func Valid(name string) bool {
	return name != "" && len(name) <= 128 && strings.TrimSpace(name) == name
}

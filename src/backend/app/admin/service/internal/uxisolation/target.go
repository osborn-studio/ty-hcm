// Package uxisolation 提供验收脚本的数据库目标隔离校验。
package uxisolation

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
)

// ValidateTarget 校验数据库目标是否与验收用途精确匹配。
func ValidateTarget(raw string, purpose string) error {
	target, err := url.Parse(raw)
	if err != nil {
		return errors.New("数据库目标格式无效")
	}
	// 仅允许本机 PostgreSQL，并拒绝用户信息中的控制字符。
	if target.Scheme != "postgres" || target.Hostname() != "127.0.0.1" || hasControlUser(target.User) {
		return errors.New("数据库目标协议、主机或用户信息无效")
	}
	port, path, ok := expectedTarget(purpose)
	if !ok {
		return errors.New("数据库目标用途无效")
	}
	// 显式端口、库名及未转义路径必须与用途一致。
	if target.Port() != port || target.Path != path || target.EscapedPath() != path {
		return errors.New("数据库目标端口或库名与用途不匹配")
	}
	// 查询参数仅允许精确的安全模式，且禁止任何片段。
	if (target.RawQuery != "" && target.RawQuery != "sslmode=disable") || strings.Contains(raw, "#") {
		return errors.New("数据库目标参数或片段无效")
	}
	return nil
}

// expectedTarget 返回验收用途对应的唯一端口和库名。
func expectedTarget(purpose string) (string, string, bool) {
	switch purpose {
	case "demo":
		return "55489", "/plat_dev", true
	case "automation":
		return "55488", "/plat_test", true
	case "per-126275":
		// Windows 可能保留原自动化端口，人员测试使用独立的固定目标。
		return "45488", "/plat_test", true
	case "restore":
		return "55490", "/plat_dev", true
	default:
		return "", "", false
	}
}

// hasControlUser 检查解码后的用户名和密码是否含控制字符。
func hasControlUser(user *url.Userinfo) bool {
	if user == nil {
		return false
	}
	password, hasPassword := user.Password()
	return containsControl(user.Username()) || (hasPassword && containsControl(password))
}

// containsControl 检查字符串中的 Unicode 控制字符。
func containsControl(value string) bool {
	for _, char := range value {
		if unicode.IsControl(char) {
			return true
		}
	}
	return false
}

// Package adminrecovery 仅供本机运维命令在失管后重新核准管理人。
package adminrecovery

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ErrInvalid 恢复参数缺失或格式有误。
var ErrInvalid = errors.New("恢复参数无效")

// Input 只接收显式的复核依据，成员与角色从锁内数据推导。
type Input struct {
	TenantID  uint32    `json:"tenantId"`  // 指定企业
	BookID    int64     `json:"bookId"`    // 指定管理账套
	UserID    uint32    `json:"userId"`    // 已核实的账号
	PersonKey string    `json:"personKey"` // 本次核准人员键
	Approval  string    `json:"approval"`  // 独立恢复批准依据
	Until     time.Time `json:"until"`     // 失效时刻，不含
	RequestID string    `json:"requestId"` // 受控请求标识
}

// requestKey 与数据库写请求唯一键采用相同的可打印字符范围。
var requestKey = regexp.MustCompile("^[!-~]{1,128}$")

// Validate 只作静态检查，期限在数据库锁内判断。
func (in Input) Validate() error {
	// PostgreSQL 只保留微秒，禁止四舍五入延长授权。
	if in.TenantID == 0 || in.BookID <= 0 || in.UserID == 0 || in.Until.IsZero() || in.Until.Nanosecond()%1000 != 0 ||
		!clean(in.PersonKey, 64) || !clean(in.Approval, 500) || !requestKey.MatchString(in.RequestID) {
		return ErrInvalid
	}
	return nil
}

// clean 拒绝控制字符、空值、额外空白和超出字段约束的文本。
func clean(s string, limit int) bool {
	return s != "" && s == strings.TrimSpace(s) && utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit &&
		strings.IndexFunc(s, unicode.IsControl) < 0
}

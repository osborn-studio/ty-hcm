// Package reply 定义命令行和 MCP 共用的返回格式、错误码、退出码，以及输出前的清洗和遮盖。
package reply

import (
	"errors"
	"net/http"
)

// Code 错误码，和 CRM 的命令行相同，同时装两个产品时不用记两套。
type Code string

// 全部错误码。新增前要先改接口约定。
const (
	Validation      Code = "VALIDATION"      // 参数不对
	Unauthenticated Code = "UNAUTHENTICATED" // 没有登录，或令牌到期、撤销、账号停用
	Forbidden       Code = "FORBIDDEN"       // 令牌或本人没有这项权限
	NotFound        Code = "NOT_FOUND"       // 没有，或无权知道有没有
	Conflict        Code = "CONFLICT"        // 账套或权限刚变过
	RateLimited     Code = "RATE_LIMITED"    // 太频繁
	Unavailable     Code = "UNAVAILABLE"     // 连不上，或对方不是 HRM
	Internal        Code = "INTERNAL"        // 系统出错
)

// 两个不属于错误的状态。
const (
	StatusOK     = "ok"            // 成功
	PendingLogin = "pending_login" // 等本人在网页允许登录
)

// exitPending 等本人允许时的退出码，它不是失败。
const exitPending = 10

// exits 错误码对应的退出码。
var exits = map[Code]int{Internal: 1, Validation: 2, Unauthenticated: 3, Forbidden: 4,
	NotFound: 5, Conflict: 6, RateLimited: 8, Unavailable: 9}

// Meanings 每个退出码的中文说明，显示在 oshrm help 里。
var Meanings = map[int]string{
	0:           "成功",
	1:           "系统出错，把请求编号告诉系统管理员",
	2:           "写法不对，核对命令和页数",
	3:           "没有登录，或登录已失效，由本人重新登录",
	4:           "没有权限，或本人拒绝了登录",
	5:           "没有找到，或没有权限查看",
	6:           "账套或权限刚变过，重新查询",
	8:           "太频繁，等一会儿再试",
	9:           "连不上，或对方不是 HRM，核对网址和网络",
	exitPending: "正在等本人在网页上允许登录，不是失败",
}

// statuses 网络状态对应的错误码，没有列出的都按系统出错处理。
var statuses = map[int]Code{
	http.StatusBadRequest:         Validation,
	http.StatusUnauthorized:       Unauthenticated,
	http.StatusForbidden:          Forbidden,
	http.StatusNotFound:           NotFound,
	http.StatusConflict:           Conflict,
	http.StatusTooManyRequests:    RateLimited,
	http.StatusBadGateway:         Unavailable,
	http.StatusServiceUnavailable: Unavailable,
	http.StatusGatewayTimeout:     Unavailable,
}

// Known 判断是不是约定里的错误码。
func (c Code) Known() bool {
	return exits[c] != 0
}

// Exit 返回错误码对应的退出码，认不出的按系统出错处理。
func (c Code) Exit() int {
	if exit := exits[c]; exit != 0 {
		return exit
	}
	return exits[Internal]
}

// FromStatus 由网络状态得到错误码。
func FromStatus(status int) Code {
	if code := statuses[status]; code != "" {
		return code
	}
	return Internal
}

// Fault 给人看的错误：发生了什么，下一步找谁、去哪。
type Fault struct {
	Code       Code `json:"code"`                        // 错误码
	Message    Text `json:"message"`                     // 原因
	Hint       Text `json:"hint,omitempty"`              // 下一步
	RequestID  Text `json:"requestId,omitempty"`         // 请求编号，供管理员排查
	RetryAfter int  `json:"retryAfterSeconds,omitempty"` // 太频繁时，多少秒以后再试
}

// NewFault 建立一条错误，文字同样经过清洗。
func NewFault(code Code, message, hint string) *Fault {
	return &Fault{Code: code, Message: Text(Clean(message)), Hint: Text(Clean(hint))}
}

// Error 实现标准错误接口。
func (f *Fault) Error() string {
	return string(f.Code) + " " + string(f.Message)
}

// AsFault 把任意错误变成统一格式，不认识的归为系统出错，并保留原因。
func AsFault(err error) *Fault {
	var own *Fault
	if errors.As(err, &own) {
		return own
	}
	return NewFault(Internal, "程序出错："+err.Error(), "请把这段话告诉系统管理员")
}

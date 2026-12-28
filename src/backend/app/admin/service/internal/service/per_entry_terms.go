// 发单密封与代录原因只交给同一事务的受控仓储，页面不能改写内部值。
package service

import (
	"regexp"

	"go-wind-admin/app/admin/service/internal/per"
)

// ProxyReason 选择原因，其他类别补充具体说明。
type ProxyReason struct {
	Kind   string // 不便使用电脑、暂时无法登录、其他
	Detail string `json:"-"` // 密封前的说明
}

// normal 本人填写不得夹带代录信息，选择其他时必须写明原因。
func (r ProxyReason) normal(mode string) (ProxyReason, bool) {
	// 本人模式不能夹带任何代录说明。
	if mode == "SELF" {
		return r, r == (ProxyReason{})
	}
	if mode != "PROXY" {
		return ProxyReason{}, false
	}
	// 预设原因只保留枚举，其他说明按操作原因上限检查。
	switch r.Kind {
	case "NO_COMPUTER", "NO_LOGIN":
		return r, r.Detail == ""
	case "OTHER":
		detail, ok := per.ProfileText(r.Detail, 500)
		r.Detail = detail
		return r, ok
	default:
		return ProxyReason{}, false
	}
}

// IssuedTerms 仅交同一事务密封，不向命令日志输出。
type IssuedTerms struct {
	Offer per.EntryOffer `json:"-"` // 核准安排
	Proxy ProxyReason    `json:"-"` // 核准代录说明
}

// entryRequest 仅允许可见非空格 ASCII，不进行截断。
var entryRequest = regexp.MustCompile("^[!-~]{1,128}$")

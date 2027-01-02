package agentaccess

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// Fault 给命令行的失败说明。文字里不能有姓名、业务内容和内部错误。
type Fault struct {
	Status     int    `json:"-"`                   // 网络状态
	RetryAfter int    `json:"-"`                   // 多少秒后再试，只用于太频繁
	Code       string `json:"code"`                // 错误码
	Message    string `json:"message"`             // 原因
	Hint       string `json:"hint,omitempty"`      // 下一步
	RequestID  string `json:"requestId,omitempty"` // 请求编号
}

// Error 只用于程序内部传递。
func (f *Fault) Error() string { return f.Code }

// 固定的失败说明。没有令牌、到期、撤销、停用都用同一句，不让对方分辨。
var (
	ErrToken     = &Fault{Status: http.StatusUnauthorized, Code: "UNAUTHENTICATED", Message: "没有登录，或登录已失效", Hint: "请重新登录"}
	ErrScope     = &Fault{Status: http.StatusForbidden, Code: "FORBIDDEN", Message: "没有这项权限", Hint: "请联系系统管理员"}
	ErrParameter = &Fault{Status: http.StatusBadRequest, Code: "VALIDATION", Message: "参数不对，或带了不支持的参数", Hint: "请改正参数"}
	ErrSlow      = &Fault{Status: http.StatusRequestTimeout, Code: "VALIDATION", Message: "网络太慢，内容没有收完", Hint: "请换个网络再试"}
	ErrPath      = &Fault{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: "没有找到，或没有权限查看"}
	ErrChanged   = &Fault{Status: http.StatusConflict, Code: "CONFLICT", Message: "账套或权限刚变过", Hint: "请重新查询一次。还不行，就先打开一次 HRM 网页再查"}
	ErrBusy      = &Fault{Status: http.StatusTooManyRequests, Code: "RATE_LIMITED", Message: "太频繁了", Hint: "请等一会儿再试", RetryAfter: 60}
	ErrClosed    = &Fault{Status: http.StatusServiceUnavailable, Code: "UNAVAILABLE", Message: "AI 接入没有开启", Hint: "请联系系统管理员"}
	ErrInternal  = &Fault{Status: http.StatusInternalServerError, Code: "INTERNAL", Message: "系统出错", Hint: "请把请求编号告诉系统管理员"}
)

// Meta 每次成功返回附带的说明。不能翻页的接口不写页数。
type Meta struct {
	RequestID string `json:"requestId"`          // 请求编号
	AsOf      string `json:"asOf,omitempty"`     // 数据时间
	Page      int    `json:"page,omitempty"`     // 第几页，从 1 开始
	PageSize  int    `json:"pageSize,omitempty"` // 每页条数
	Total     *int   `json:"total,omitempty"`    // 本人可见的总数，0 也要写出
	HasMore   *bool  `json:"hasMore,omitempty"`  // 后面还有没有
}

// envelope 统一外壳。不用 protobuf 的写法，它会省掉 0 和 false。
type envelope struct {
	OK     bool   `json:"ok"`              // 是否成功
	Status string `json:"status"`          // ok、pending_login 或 error
	Data   any    `json:"data,omitempty"`  // 内容
	Meta   *Meta  `json:"meta,omitempty"`  // 附带说明
	Error  *Fault `json:"error,omitempty"` // 失败原因
}

// Succeed 写出成功的返回。status 平时写 ok，等待本人允许时写 pending_login。
func Succeed(w http.ResponseWriter, status string, data any, meta Meta) {
	if meta.AsOf == "" {
		meta.AsOf = time.Now().Format(time.RFC3339)
	}
	write(w, http.StatusOK, envelope{OK: true, Status: status, Data: data, Meta: &meta})
}

// Fail 写出失败的返回。不认识的错误一律写成系统出错，不带原因。
func Fail(w http.ResponseWriter, err error, requestID string) {
	var known *Fault
	if !errors.As(err, &known) {
		known = ErrInternal
	}
	// 固定说明是共用的，改动前先复制。
	out := *known
	out.RequestID = requestID
	if out.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	if out.Status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", strconv.Itoa(max(out.RetryAfter, 1)))
	}
	write(w, out.Status, envelope{Status: "error", Error: &out})
}

// write 所有返回都不许缓存。先完整写成文字再发送，避免发出半份内容。
func write(w http.ResponseWriter, status int, body envelope) {
	raw, err := json.Marshal(body)
	if err != nil {
		status, raw = http.StatusInternalServerError, []byte(`{"ok":false,"status":"error","error":{"code":"INTERNAL","message":"系统出错"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	// 对方断开时无法补救，不记录内容。
	_, _ = w.Write(raw)
}

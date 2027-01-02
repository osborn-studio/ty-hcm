package reply

import (
	"bytes"
	"encoding/json"
	"regexp"
)

// Meta 每次返回附带的说明。没有翻页的查询不带页数。
type Meta struct {
	RequestID Text   `json:"requestId,omitempty"` // 请求编号
	AsOf      Text   `json:"asOf,omitempty"`      // 数据时间
	Page      int    `json:"page,omitempty"`      // 第几页，从 1 开始
	PageSize  int    `json:"pageSize,omitempty"`  // 每页条数
	Total     *int   `json:"total,omitempty"`     // 本人可见的总数，0 也要写出
	HasMore   *bool  `json:"hasMore,omitempty"`   // 后面还有没有
	Notice    string `json:"notice,omitempty"`    // 固定提醒，由本程序填写
}

// LoginView 登录时给本人看的内容，不含取令牌用的凭据。
type LoginView struct {
	VerificationURL string `json:"verificationUrl"` // 要在浏览器打开的网址
	UserCode        string `json:"userCode"`        // 要核对的短码
	ExpiresAt       string `json:"expiresAt"`       // 短码失效时间
}

// Next 接下来要做的事。
type Next struct {
	Message  string `json:"message"`            // 该告诉用户什么
	Complete string `json:"complete,omitempty"` // 本人允许以后要运行的命令
}

// Document 程序的唯一输出：成功带 data，等待带 login 和 next，失败带 error。
type Document struct {
	OK     bool       `json:"ok"`              // 是否成功
	Status string     `json:"status"`          // ok、pending_login 或 error
	Data   any        `json:"data,omitempty"`  // 查询结果
	Meta   *Meta      `json:"meta,omitempty"`  // 附带说明
	Login  *LoginView `json:"login,omitempty"` // 等待允许时的网址和短码
	Next   *Next      `json:"next,omitempty"`  // 接下来要做的事
	Error  *Fault     `json:"error,omitempty"` // 失败原因
}

// Done 成功的返回。
func Done(data any, meta *Meta) Document {
	return Document{OK: true, Status: StatusOK, Data: data, Meta: meta}
}

// Failed 失败的返回。
func Failed(f *Fault) Document {
	return Document{Status: "error", Error: f}
}

// Exit 返回对应的退出码。
func (d Document) Exit() int {
	if d.Error != nil {
		return d.Error.Code.Exit()
	}
	if d.Status == PendingLogin {
		return exitPending
	}
	return 0
}

// secrets 令牌和取令牌用的凭据都有固定开头，输出前一律遮住。
var secrets = regexp.MustCompile(`oshrm_(pat|dev)_[A-Za-z0-9_-]+`)

// Mask 遮住文字里的令牌。
func Mask(text string) string {
	return secrets.ReplaceAllString(text, "（已隐藏）")
}

// Encode 写成一份完整的 JSON，以换行结束。pretty 表示分行缩进，方便人看。
func (d Document) Encode(pretty bool) []byte {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	// 内容都是本程序自己的类型，写不出来说明程序有错，也要给出完整的 JSON。
	if err := enc.Encode(d); err != nil {
		return Failed(AsFault(err)).Encode(pretty)
	}
	return []byte(Mask(out.String()))
}

package hr

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"oshrm/internal/reply" // 统一的错误码
)

// Version 本程序的版本号。
const Version = "0.1.0"

// 网络访问的上限。
const (
	callLimit = 15 * time.Second // 一次请求最多等多久
	bodyLimit = 2 << 20          // 返回内容最多多少字节
)

// transport 所有请求共用的连接设置，证书检查用系统默认的。
var transport = http.DefaultTransport.(*http.Transport).Clone()

// client 只连一个地址的网络访问。
type client struct {
	server  string        // 已核对过的网址
	channel string        // 来自命令行还是 MCP
	limit   time.Duration // 最多等多久
}

// request 一次请求。令牌单独放，只会进请求头。
type request struct {
	method string     // 请求方式
	path   string     // 固定地址，不来自用户或资料
	query  url.Values // 页数
	body   any        // 正文，没有时为空
	token  string     // 令牌，登录时为空
}

// envelope 后端返回的统一外壳。
type envelope struct {
	OK     bool            `json:"ok"`     // 是否成功
	Status string          `json:"status"` // 状态
	Data   json.RawMessage `json:"data"`   // 内容，由各查询自己解析
	Meta   reply.Meta      `json:"meta"`   // 附带说明
	Error  *reply.Fault    `json:"error"`  // 失败原因
}

// hints 后端没有写下一步时，用这里的说法。
var hints = map[reply.Code]reply.Text{
	reply.Validation:  "请运行 oshrm help 核对写法",
	reply.Forbidden:   "请联系系统管理员",
	reply.NotFound:    "请核对要查的内容",
	reply.Conflict:    "请重新查询一次。还不行，就先打开一次 HRM 网页再查",
	reply.RateLimited: "请等一会儿再试，不要连续重试",
	reply.Unavailable: "请核对网址，并确认这台电脑的浏览器能打开 HRM",
	reply.Internal:    "请把请求编号告诉系统管理员",
}

// loginHint 没有登录时的下一步。
const loginHint = "请运行 oshrm login，由你本人在网页上点「允许」"

// call 发一次请求。不跟随跳转，不重试。
func (c client) call(ctx context.Context, r request) (envelope, error) {
	ctx, cancel := context.WithTimeout(ctx, c.limit)
	defer cancel()
	req, err := c.build(ctx, r)
	if err != nil {
		return envelope{}, err
	}
	// 遇到跳转时停在原地，令牌不会跟到别处。
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := (&http.Client{Transport: transport, CheckRedirect: stay}).Do(req)
	if err != nil {
		return envelope{}, offline(err)
	}
	defer res.Body.Close()
	return read(res)
}

// build 组装请求：地址、正文和请求头。
func (c client) build(ctx context.Context, r request) (*http.Request, error) {
	var body io.Reader
	// 只有登录的两步带正文。
	if r.body != nil {
		raw, err := json.Marshal(r.body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	// 地址只由核对过的网址和固定路径拼成。
	req, err := http.NewRequestWithContext(ctx, r.method, c.server+r.path, body)
	if err != nil {
		return nil, err
	}
	req.URL.RawQuery = r.query.Encode()
	c.sign(req, r.token)
	return req, nil
}

// sign 写请求头。令牌只放在这里，不进地址和正文。
func (c client) sign(req *http.Request, token string) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "oshrm/"+Version)
	req.Header.Set("X-Oshrm-Channel", c.channel)
	// 登录的两步不带任何已有的令牌。
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
}

// offline 说明为什么没有连上。
func offline(err error) error {
	var outer *url.Error
	if errors.As(err, &outer) && outer.Timeout() {
		return reply.NewFault(reply.Unavailable, "HRM 没有及时回答，已超时", string(hints[reply.Unavailable]))
	}
	// 去掉外层的地址，只留原因，例如证书不对或域名不存在。
	if outer != nil {
		err = outer.Err
	}
	return reply.NewFault(reply.Unavailable, "连不上 HRM，"+reason(err)+"（"+err.Error()+"）", string(hints[reply.Unavailable]))
}

// reason 用中文说明原因，原来的英文放在后面供管理员排查。
func reason(err error) string {
	var cert *tls.CertificateVerificationError
	var name *net.DNSError
	switch {
	case errors.As(err, &cert):
		return "证书有问题"
	case errors.As(err, &name):
		return "找不到这个网址"
	}
	return "没有响应"
}

// odd 对方的返回不符合约定，多半是网址不对，或中间有登录页。
func odd(why string) error {
	return reply.NewFault(reply.Unavailable, "对方的返回不是 HRM 的格式："+why, string(hints[reply.Unavailable]))
}

// read 读出并核对统一外壳。
func read(res *http.Response) (envelope, error) {
	var out envelope
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return out, odd("要求跳转到别的地址，已停止")
	}
	kind, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		return out, odd("不是 JSON")
	}
	// 多读一个字节，用来判断有没有超出。
	raw, err := io.ReadAll(io.LimitReader(res.Body, bodyLimit+1))
	if err != nil {
		return out, offline(err)
	}
	if len(raw) > bodyLimit {
		return out, odd("内容过大")
	}
	if json.Unmarshal(raw, &out) != nil {
		return out, odd("内容不完整")
	}
	return out.check(res)
}

// check 成功和失败各自要齐全，状态和内容矛盾时不采用。
func (e envelope) check(res *http.Response) (envelope, error) {
	good := res.StatusCode < 300 && (e.Status == reply.StatusOK || e.Status == reply.PendingLogin)
	if e.OK && good {
		return e, nil
	}
	if e.OK || e.Error == nil || e.Error.Code == "" || res.StatusCode < 400 {
		return e, odd("状态和内容对不上")
	}
	return e, refine(e.Error, res)
}

// refine 补齐失败说明：认不出的代码按网络状态归类，没登录时写明怎样登录。
func refine(f *reply.Fault, res *http.Response) error {
	if !f.Code.Known() {
		f.Code = reply.FromStatus(res.StatusCode)
	}
	if f.Hint == "" {
		f.Hint = hints[f.Code]
	}
	if f.Code == reply.Unauthenticated {
		f.Hint = loginHint
	}
	// 只有太频繁才给出等待时间，并限制在一小时内。
	wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
	f.RetryAfter = 0
	if f.Code == reply.RateLimited {
		f.RetryAfter = min(max(wait, 1), 3600)
	}
	return f
}

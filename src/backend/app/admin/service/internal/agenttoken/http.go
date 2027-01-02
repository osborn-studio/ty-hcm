// /agent/v1/ 的全部请求都在这里接管，不经过网页接口的路由，也不认网页登录。
package agenttoken

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/agentaccess"
	"go-wind-admin/app/admin/service/internal/throttle"
)

// 挂载处的固定值。
const (
	Prefix      = "/agent/v1"      // 命令行和 MCP 只用这一段地址。
	timeLimit   = 10 * time.Second // 与网页接口的超时相同。
	bodyLimit   = 4096             // 登录两步的正文都很短。
	deviceLimit = 64               // 电脑名字最多几个字。
)

// route 一个地址的方法和操作名。
type route struct {
	method string // 只接受这一种方法
	op     string // 使用记录里的操作名
}

// 自己处理的三个操作。
const (
	opStart = "login-start" // 发起登录。
	opPoll  = "login-poll"  // 取回结果。
	opToken = "token"       // 令牌自己的情况。
	opOther = "other"       // 不认识的地址，不写原文。
)

// routes 约定第 1 节的全部地址。不在这里的一律 404。
var routes = map[string]route{
	Prefix + "/login/start": {http.MethodPost, opStart},
	Prefix + "/login/poll":  {http.MethodPost, opPoll},
	Prefix + "/token":       {http.MethodGet, opToken},
	// 以下四个交给只读接口处理。
	Prefix + "/me":        {http.MethodGet, "me"},
	Prefix + "/todos":     {http.MethodGet, "todos"},
	Prefix + "/org-units": {http.MethodGet, "org-units"},
	Prefix + "/positions": {http.MethodGet, "positions"},
}

// Owns 判断请求是不是归这里处理。
func Owns(r *http.Request) bool {
	return r.URL.Path == Prefix || strings.HasPrefix(r.URL.Path, Prefix+"/")
}

// usageKey 使用记录在上下文里的键。
type usageKey struct{}

// usage 一次请求的使用记录。
type usage struct {
	token int64 // 令牌编号，没有认出时为零
}

// note 记下这次用的是哪个令牌。
func note(ctx context.Context, id int64) {
	if u, ok := ctx.Value(usageKey{}).(*usage); ok {
		u.token = id
	}
}

// recorder 记下返回的状态，供使用记录和中断处理判断。
type recorder struct {
	http.ResponseWriter
	status int // 还没有写出时为零
}

// WriteHeader 先记下再写出。
func (w *recorder) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Write 没有先写状态时按成功记。
func (w *recorder) Write(raw []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(raw)
}

// Serve 统一加请求编号、超时、异常恢复和使用记录。reads 是四个只读接口，没有接上时返回 404。
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, reads http.Handler) {
	id, used, out := "req-"+rand.Text()[:16], &usage{}, &recorder{ResponseWriter: w}
	w.Header().Set("X-Request-Id", id)
	ctx, stop := context.WithTimeout(agentaccess.WithRequestID(context.WithValue(r.Context(), usageKey{}, used), id), timeLimit)
	defer stop()
	op := operation(r)
	defer func() {
		// 框架的恢复处理会把请求写进日志，里面有令牌，所以在这里先接住，只记类型。
		if bad := recover(); bad != nil {
			log.Printf("AGENT_PANIC op=%s type=%T request=%s\n%s", op, bad, id, debug.Stack())
			if out.status == 0 {
				agentaccess.Fail(out, agentaccess.ErrInternal, id)
			}
		}
		log.Printf("AGENT_USE token=%d op=%s result=%d at=%s request=%s", used.token, op, out.status, time.Now().UTC().Format(time.RFC3339), id)
	}()
	s.dispatch(out, r.WithContext(ctx), reads)
}

// operation 使用记录里的操作名。地址原文可能带着令牌，不写。
func operation(r *http.Request) string {
	if one, ok := routes[r.URL.Path]; ok {
		return one.op
	}
	return opOther
}

// dispatch 先看总开关，再认地址。关闭时不说明地址存不存在。
func (s *Service) dispatch(w http.ResponseWriter, r *http.Request, reads http.Handler) {
	id := agentaccess.RequestID(r.Context())
	if !s.Enabled() {
		agentaccess.Fail(w, agentaccess.ErrClosed, id)
		return
	}
	one, ok := routes[r.URL.Path]
	own := map[string]func(*http.Request) (answered, error){opStart: s.replyStart, opPoll: s.replyPoll, opToken: s.replyToken}[one.op]
	// 没有接上只读接口时，这几个地址也按不存在处理。
	switch {
	case !ok || r.Method != one.method || own == nil && reads == nil:
		agentaccess.Fail(w, agentaccess.ErrPath, id)
	case own == nil:
		reads.ServeHTTP(w, r)
	default:
		finish(w, r, own)
	}
}

// finish 写出自己处理的接口的结果。
func finish(w http.ResponseWriter, r *http.Request, own func(*http.Request) (answered, error)) {
	id := agentaccess.RequestID(r.Context())
	got, err := own(r)
	if err != nil {
		agentaccess.Fail(w, known(err, id), id)
		return
	}
	agentaccess.Succeed(w, got.status, got.data, agentaccess.Meta{RequestID: id})
}

// known 不认识的错误只记类型，返回里写成系统出错。
func known(err error, id string) error {
	var fault *agentaccess.Fault
	if !errors.As(err, &fault) {
		log.Printf("AGENT_FAILED type=%T request=%s", err, id)
	}
	return err
}

// answered 自己处理的接口的成功内容。
type answered struct {
	status string // ok 或 pending_login
	data   any    // 内容，还在等时为空
}

// startAnswer 发起登录的返回，字段见约定第 3.1 节。
type startAnswer struct {
	DeviceCode string `json:"deviceCode"`       // 取令牌用的凭据
	UserCode   string `json:"userCode"`         // 给人核对的短码
	Path       string `json:"verificationPath"` // 站内路径
	ExpiresIn  int    `json:"expiresIn"`        // 多少秒后失效
	Interval   int    `json:"interval"`         // 隔几秒查一次
}

// replyStart 发起登录，不用登录，按来源地址限次数。
func (s *Service) replyStart(r *http.Request) (answered, error) {
	if wait, ok := s.starts.TakeSource(r.Context()); !ok {
		return answered{}, busy(throttle.Seconds(wait))
	}
	var in struct {
		DeviceName string `json:"deviceName"` // 对方自报的电脑名字
		Channel    string `json:"channel"`    // cli 或 mcp
	}
	if err := decode(r, &in); err != nil {
		return answered{}, err
	}
	name := cleanName(in.DeviceName)
	if name == "" || utf8.RuneCountInString(name) > deviceLimit || in.Channel != "cli" && in.Channel != "mcp" {
		return answered{}, agentaccess.ErrParameter
	}
	got, err := s.logins.start(name, in.Channel)
	return answered{"ok", startAnswer{DeviceCode: got.DeviceCode, UserCode: got.UserCode, Path: "/agent-login?code=" + got.UserCode,
		ExpiresIn: int(lifetime / time.Second), Interval: int(interval / time.Second)}}, err
}

// decode 正文只接受一份写法严格的 JSON，不认识的字段和网址参数都拒绝。
func decode(r *http.Request, in any) error {
	if r.URL.RawQuery != "" {
		return agentaccess.ErrParameter
	}
	// 先收完再解析，解析器不会保留超时这个原因。
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, bodyLimit))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return agentaccess.ErrSlow
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err != nil || d.Decode(in) != nil {
		return agentaccess.ErrParameter
	}
	// 后面还有内容时不是一份 JSON。
	if _, err = d.Token(); !errors.Is(err, io.EOF) {
		return agentaccess.ErrParameter
	}
	return nil
}

// cleanName 去掉控制字符和看不见的排版字符，避免名字在网页上被改变次序或换行。
func cleanName(name string) string {
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.In(c, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return c
	}, name))
}

// tokenAnswer 取回时的返回，令牌只在这里出现一次。
type tokenAnswer struct {
	Token string `json:"token"` // 令牌原文
	tokenStatus
}

// replyPoll 查本人允许了没有，允许后取回令牌。
func (s *Service) replyPoll(r *http.Request) (answered, error) {
	var in struct {
		DeviceCode string `json:"deviceCode"` // 取令牌用的凭据
	}
	if err := decode(r, &in); err != nil {
		return answered{}, err
	}
	if in.DeviceCode == "" {
		return answered{}, agentaccess.ErrParameter
	}
	// 本人还没有允许时不算失败，调用方稍后再问。
	got, ready, err := s.collect(r.Context(), in.DeviceCode)
	if err != nil {
		return answered{}, err
	}
	if !ready {
		return answered{status: "pending_login"}, nil
	}
	note(r.Context(), got.row.ID)
	return answered{"ok", tokenAnswer{Token: got.token, tokenStatus: describe(got.row, got.book)}}, nil
}

// replyToken 令牌自己的情况，不接受任何参数。
func (s *Service) replyToken(r *http.Request) (answered, error) {
	if r.URL.RawQuery != "" {
		return answered{}, agentaccess.ErrParameter
	}
	out, err := s.own(r)
	return answered{"ok", out}, err
}

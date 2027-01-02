package hr

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"time"

	"oshrm/internal/reply"
)

// reuseMargin 短码剩下的时间少于这个数就换新的，免得本人来不及点。
const reuseMargin = 30 * time.Second

// userForm 短码只能是四位加四位，别的文字不显示给用户。
var userForm = regexp.MustCompile(`^[A-Z0-9]{4}-[A-Z0-9]{4}$`)

// startBody 发起登录的正文。
type startBody struct {
	DeviceName string `json:"deviceName"` // 这台电脑的名字
	Channel    string `json:"channel"`    // 来源
}

// startData 发起登录的返回。
type startData struct {
	DeviceCode       string     `json:"deviceCode"`       // 取令牌用的凭据
	UserCode         string     `json:"userCode"`         // 短码
	VerificationPath reply.Text `json:"verificationPath"` // 给本人打开的站内路径
	ExpiresIn        int        `json:"expiresIn"`        // 多少秒后失效
	Interval         int        `json:"interval"`         // 隔几秒查一次
}

// pollBody 取回结果的正文。
type pollBody struct {
	DeviceCode string `json:"deviceCode"` // 取令牌用的凭据
}

// tokenData 令牌的说明，取回时另带一次令牌。
type tokenData struct {
	Token      string       `json:"token"`      // 令牌，只在取回时有
	DeviceName reply.Text   `json:"deviceName"` // 本人给这台电脑起的名字
	Scopes     []reply.Text `json:"scopes"`     // 能读哪几项
	Book       reply.Text   `json:"book"`       // 账套名称
	ExpiresAt  reply.Text   `json:"expiresAt"`  // 到期时间
}

// Access 给用户看的登录状态。
type Access struct {
	Server     string     `json:"server"`               // HRM 的网址
	DeviceName reply.Text `json:"deviceName,omitempty"` // 网页上显示的电脑名字
	CanRead    []string   `json:"canRead"`              // 能读哪几项
	Book       reply.Text `json:"book,omitempty"`       // 账套名称
	ExpiresAt  reply.Text `json:"expiresAt,omitempty"`  // 到期时间
	DaysLeft   *int       `json:"daysLeft,omitempty"`   // 还剩几天
}

// Start 发起登录，马上返回网址和短码，不等待。
func (s Service) Start(ctx context.Context, server string) reply.Document {
	kept, err := s.session()
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	if server == "" {
		server = kept.Server
	}
	// 从来没有设置过网址。
	if server == "" {
		return reply.Failed(reply.AsFault(Session{}.absent()))
	}
	if server, err = Address(server); err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	// 短码还有效就沿用，本人不会面对两个短码。
	if p := kept.Pending; p != nil && p.Server == server && s.Now().Add(reuseMargin).Before(p.ExpiresAt) {
		return p.waiting()
	}
	return s.begin(ctx, kept, server)
}

// begin 向后端要短码，存好以后才显示，免得本人白点一次。
func (s Service) begin(ctx context.Context, kept Session, server string) reply.Document {
	body := startBody{DeviceName: s.Device, Channel: s.Channel}
	e, err := s.client(server).call(ctx, request{method: http.MethodPost, path: "/agent/v1/login/start", body: body})
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	kept.Pending, err = s.pending(e.Data, server)
	// 还没有令牌时先记下网址，短码过期以后不用再写一遍。有令牌时不动，令牌只认原来的网址。
	if kept.Token == "" {
		kept.Server = server
	}
	if err == nil {
		err = s.keep(kept)
	}
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	return kept.Pending.waiting()
}

// pending 核对后端给的短码、地址和凭据，写法不对就不用。
func (s Service) pending(raw []byte, server string) (*Pending, error) {
	var d startData
	if json.Unmarshal(raw, &d) != nil || !deviceForm.MatchString(d.DeviceCode) || !userForm.MatchString(d.UserCode) {
		return nil, odd("短码或凭据的写法不对")
	}
	page := link(server, d.VerificationPath)
	// 有效时间最多 10 分钟，查询间隔最短 1 秒。
	if page == "" || d.ExpiresIn < 1 || d.ExpiresIn > 600 {
		return nil, odd("登录地址或有效时间不对")
	}
	return &Pending{Server: server, DeviceCode: d.DeviceCode, UserCode: d.UserCode, URL: page,
		ExpiresAt: s.Now().Add(time.Duration(d.ExpiresIn) * time.Second), Interval: min(max(d.Interval, 1), 60)}, nil
}

// waiting 等本人允许时的返回，不含取令牌用的凭据。
func (p *Pending) waiting() reply.Document {
	return reply.Document{OK: true, Status: reply.PendingLogin,
		Login: &reply.LoginView{VerificationURL: p.URL, UserCode: p.UserCode, ExpiresAt: p.ExpiresAt.Format(time.RFC3339)},
		Next: &reply.Next{Complete: "oshrm login --complete",
			Message: "请本人在浏览器打开网址，核对短码后点「允许」，只允许自己刚刚发起的登录。AI 工具读取的内容会发送给该工具的模型提供商"}}
}

// Collect 查一次登录结果，不等待。
func (s Service) Collect(ctx context.Context) reply.Document {
	kept, err := s.session()
	if err == nil && kept.Pending == nil {
		err = reply.NewFault(reply.Unauthenticated, "没有正在等待的登录", loginHint)
	}
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	body := pollBody{DeviceCode: kept.Pending.DeviceCode}
	e, err := s.client(kept.Pending.Server).call(ctx, request{method: http.MethodPost, path: "/agent/v1/login/poll", body: body})
	if err != nil {
		return s.settle(kept, reply.AsFault(err))
	}
	// 本人还没有点。
	if e.Status == reply.PendingLogin {
		return kept.Pending.waiting()
	}
	return s.accept(kept, e.Data)
}

// settle 被拒绝或已失效时清掉这次登录，临时出错时留着，下次还能再查。
func (s Service) settle(kept Session, f *reply.Fault) reply.Document {
	if f.Code == reply.Forbidden || f.Code == reply.Unauthenticated {
		kept.Pending = nil
		if err := s.keep(kept); err != nil {
			return reply.Failed(reply.AsFault(err))
		}
	}
	return reply.Failed(f)
}

// accept 保存令牌。网址和令牌一起换，旧令牌不会留给新网址。
func (s Service) accept(kept Session, raw []byte) reply.Document {
	var d tokenData
	if json.Unmarshal(raw, &d) != nil || !tokenForm.MatchString(d.Token) {
		return reply.Failed(reply.AsFault(odd("令牌的写法不对")))
	}
	next := Session{Server: kept.Pending.Server, Token: d.Token}
	if err := s.keep(next); err != nil {
		f := reply.AsFault(err)
		f.Message = "已经允许，但令牌没能存下来：" + f.Message
		f.Hint = "请在 HRM 网页的「AI 工具」里撤销这次登录，处理好以后再重新登录"
		return reply.Failed(f)
	}
	out := reply.Done(d.access(next.Server, s.Now()), nil)
	// 每人的令牌个数有限，换下来的那个要由本人撤销。
	if kept.Token != "" {
		out.Next = &reply.Next{Message: "这台电脑原来的令牌已经不用了，请在 HRM 网页的「AI 工具」里撤销"}
	}
	return out
}

// Await 有人在终端前看着时，一直等到有结果，最晚到短码失效为止。
func (s Service) Await(ctx context.Context, sleep func(time.Duration)) reply.Document {
	kept, err := s.session()
	if err != nil || kept.Pending == nil {
		return s.Collect(ctx)
	}
	usual := time.Duration(kept.Pending.Interval) * time.Second
	// 每次先等再查，避免一发起就去打扰后端。
	for wait := usual; s.Now().Before(kept.Pending.ExpiresAt); {
		sleep(wait)
		d := s.Collect(ctx)
		// 有了结果就结束，临时断网和太频繁时接着等。
		if d.Status != reply.PendingLogin && (d.Error == nil || d.Error.Code != reply.Unavailable && d.Error.Code != reply.RateLimited) {
			return d
		}
		wait = usual
		if d.Error != nil && d.Error.RetryAfter > 0 {
			wait = time.Duration(d.Error.RetryAfter) * time.Second
		}
	}
	return s.settle(kept, reply.NewFault(reply.Unauthenticated, "短码已过期，没有等到允许", loginHint))
}

// access 换成给人看的写法，范围按固定顺序写中文名称。
func (d tokenData) access(server string, now time.Time) Access {
	out := Access{Server: server, DeviceName: d.DeviceName, CanRead: []string{}, Book: d.Book, ExpiresAt: d.ExpiresAt}
	for _, q := range Queries {
		if slices.Contains(d.Scopes, reply.Text(q.Scope)) {
			out.CanRead = append(out.CanRead, q.Title)
		}
	}
	// 时间写法不对时只是不算天数，不影响登录。
	if until, err := time.Parse(time.RFC3339, string(d.ExpiresAt)); err == nil {
		days := int(until.Sub(now).Hours() / 24)
		out.DaysLeft = &days
	}
	return out
}

// Status 向后端核对令牌现在还能不能用，本机的记录不算数。
func (s Service) Status(ctx context.Context) reply.Document {
	kept, err := s.ready()
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	// 这个接口只说令牌自己的情况，不带任何业务资料。
	e, err := s.client(kept.Server).call(ctx, request{method: http.MethodGet, path: "/agent/v1/token", token: kept.Token})
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	var d tokenData
	if json.Unmarshal(e.Data, &d) != nil {
		return reply.Failed(reply.AsFault(odd("字段不符合约定")))
	}
	return reply.Done(d.access(kept.Server, s.Now()), nil)
}

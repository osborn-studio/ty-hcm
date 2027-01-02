package hr

import (
	"encoding/json"
	"regexp"
	"time"

	"oshrm/internal/reply"
	"oshrm/internal/vault"
)

// 两种凭据的固定写法。写法不对的一律不用，也就不会有换行之类的字符混进请求头。
var (
	tokenForm  = regexp.MustCompile(`^oshrm_pat_[A-Za-z0-9_-]{32,128}$`)
	deviceForm = regexp.MustCompile(`^oshrm_dev_[A-Za-z0-9_-]{32,128}$`)
)

// Service 命令行和 MCP 共用的取数入口。
type Service struct {
	Store   vault.Store      // 登录信息存在哪
	Channel string           // cli 或 mcp，只用来显示来源
	Device  string           // 这台电脑的名字，给本人核对用
	Now     func() time.Time // 当前时间
	Limit   time.Duration    // 一次请求最多等多久，不填用默认值
}

// Session 本机保存的全部内容。令牌和签发它的网址放在一起，不会发给别的地址。
type Session struct {
	Server  string   `json:"server"`            // HRM 的网址
	Token   string   `json:"token,omitempty"`   // 令牌
	Pending *Pending `json:"pending,omitempty"` // 正在等本人允许的登录
}

// Pending 一次还没完成的登录。
type Pending struct {
	Server     string    `json:"server"`     // 向哪个网址发起
	DeviceCode string    `json:"deviceCode"` // 取令牌用的凭据，不显示
	UserCode   string    `json:"userCode"`   // 给本人核对的短码
	URL        string    `json:"url"`        // 给本人打开的网址
	ExpiresAt  time.Time `json:"expiresAt"`  // 短码失效时间
	Interval   int       `json:"interval"`   // 隔几秒查一次
}

// client 建立到某个网址的访问。
func (s Service) client(server string) client {
	limit := s.Limit
	if limit == 0 {
		limit = callLimit
	}
	return client{server: server, channel: s.Channel, limit: limit}
}

// session 读出本机保存的内容，没有保存过时返回空的。
func (s Service) session() (Session, error) {
	var kept Session
	raw, err := s.Store.Load()
	if err != nil || len(raw) == 0 {
		return kept, err
	}
	// 内容坏了不能当成没登录，要让本人知道。
	if json.Unmarshal(raw, &kept) != nil || !kept.sound() {
		return Session{}, reply.NewFault(reply.Internal, "本机保存的登录信息已损坏", "请运行 oshrm logout，再重新登录")
	}
	return kept, nil
}

// ready 读出已经登录的内容，没有登录时说明怎么办。
func (s Service) ready() (Session, error) {
	kept, err := s.session()
	if err == nil && kept.Token == "" {
		err = kept.absent()
	}
	return kept, err
}

// sound 核对保存的内容有没有被改坏。
func (k Session) sound() bool {
	if k.Token != "" && !tokenForm.MatchString(k.Token) {
		return false
	}
	for _, server := range k.servers() {
		if clean, err := Address(server); err != nil || clean != server {
			return false
		}
	}
	return k.Token == "" || k.Server != ""
}

// servers 列出保存内容里出现的网址。
func (k Session) servers() []string {
	var out []string
	if k.Server != "" {
		out = append(out, k.Server)
	}
	if k.Pending != nil {
		out = append(out, k.Pending.Server)
	}
	return out
}

// keep 保存。
func (s Service) keep(kept Session) error {
	raw, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return s.Store.Save(raw)
}

// absent 还没有登录时的说明，按走到哪一步给出不同的下一步。
func (k Session) absent() error {
	hint := loginHint
	// 有一次登录还在等，就提示去取结果。
	if k.Pending != nil {
		hint = "你有一次登录还在等待。本人在网页上允许以后，请运行 oshrm login --complete"
	} else if k.Server == "" {
		hint = "请运行 oshrm login --server 加上 HRM 的网址，网址向系统管理员要"
	}
	return reply.NewFault(reply.Unauthenticated, "还没有登录 HRM", hint)
}

// Logout 删掉本机的令牌，留下网址。内容坏了也要能清掉。
func (s Service) Logout() reply.Document {
	kept, err := s.session()
	removed := err != nil || kept.Token != "" || kept.Pending != nil
	if err != nil {
		err = s.Store.Clear()
	} else if removed {
		err = s.keep(Session{Server: kept.Server})
	}
	if err != nil {
		return reply.Failed(reply.AsFault(err))
	}
	d := reply.Done(map[string]bool{"removed": removed}, nil)
	// 本机删掉不等于失效，要提醒本人去网页撤销。
	d.Next = &reply.Next{Message: "本机已没有令牌。要让它在服务器上也失效，请在 HRM 网页的「AI 工具」里点「撤销」"}
	return d
}

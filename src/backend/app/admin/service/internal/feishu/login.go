// 一次飞书登录的步骤：开始、核对校验值、核实身份，以及绑定页凭据的使用。
package feishu

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 两种打开方式。客户端取登录码的接口没有 PKCE 参数，所以分开处理。
const (
	ModeClient  = "CLIENT"  // 在飞书里打开。
	ModeBrowser = "BROWSER" // 普通浏览器跳转授权。
)

// ErrInvalid 打开方式或摘要格式不对。
var ErrInvalid = errors.New("invalid")

// challengeFormat S256 摘要固定为 43 位 base64url。
var challengeFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Login 飞书登录的全部运行状态。没有开启时调用方持有空指针。
type Login struct {
	cfg     Config          // 已核对的配置。
	client  *client         // 飞书连接层。
	states  *vault[attempt] // 一次性校验值。
	tickets *vault[unbound] // 绑定页凭据。
	Links   *Links          // 绑定记录。
}

// New 装配飞书登录。正式启动时传输层必须为空，只有测试传入替身。
func New(db *ent.Client, cfg Config, rt http.RoundTripper) *Login {
	return &Login{cfg: cfg, client: newClient(cfg, rt), states: newVault[attempt](stateLife), tickets: newVault[unbound](ticketLife),
		Links: &Links{db: db, tenant: cfg.TenantID, provider: cfg.provider()}}
}

// AppID 供页面取登录码，不是机密。
func (l *Login) AppID() string { return l.cfg.AppID }

// TenantID 绑定只在这家 HR 企业内有效。
func (l *Login) TenantID() uint32 { return l.cfg.TenantID }

// Started 一次登录开始后交给页面的内容。
type Started struct {
	State        string        // 一次性校验值。
	AuthorizeURL string        // 仅浏览器方式。
	Life         time.Duration // 有效期。
}

// Begin 发出一次性校验值。浏览器方式必须先登记摘要，客户端方式不得带摘要。
func (l *Login) Begin(mode, challenge string) (Started, error) {
	browser := mode == ModeBrowser && challengeFormat.MatchString(challenge)
	if !browser && (mode != ModeClient || challenge != "") {
		return Started{}, ErrInvalid
	}
	state, err := l.states.put(attempt{challenge: challenge})
	// 存放已满时不发放。
	if err != nil {
		return Started{}, err
	}
	out := Started{State: state, Life: stateLife}
	if browser {
		out.AuthorizeURL = l.client.authorizeURL(state, challenge)
	}
	return out, nil
}

// Confirm 核对校验值属于同一个页面。无论结果如何都立即作废，不能拿同一个值反复试。
func (l *Login) Confirm(state, verifier string) error {
	matched := false
	l.states.use(state, func(a *attempt) bool {
		matched = a.match(verifier)
		return false
	})
	if !matched {
		return ErrState
	}
	return nil
}

// match 客户端方式不得带原文。浏览器方式的原文只在发起登录的标签页里，换浏览器必然不符。
func (a *attempt) match(verifier string) bool {
	if a.challenge == "" {
		return verifier == ""
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(a.challenge)) == 1
}

// Identify 向飞书核实本人，并逐字核对企业。企业不符时只带回企业编号供业务记录取摘要。
func (l *Login) Identify(ctx context.Context, g Grant) (Person, error) {
	p, err := l.client.identify(ctx, g)
	if err != nil {
		return Person{}, err
	}
	if subtle.ConstantTimeCompare([]byte(p.TenantKey), []byte(l.cfg.TenantKey)) != 1 {
		return Person{TenantKey: p.TenantKey}, ErrTenant
	}
	return p, nil
}

// Page 绑定页需要的凭据。
type Page struct {
	Ticket string        // 凭据原文，只交给当前页面。
	Left   int           // 可以核对口令的次数。
	Life   time.Duration // 有效期。
}

// Page 为已经确认但没有绑定的飞书身份发出凭据。
func (l *Login) Page(openID string) (Page, error) {
	ticket, err := l.tickets.put(unbound{openID: openID, left: ticketUses})
	if err != nil {
		return Page{}, err
	}
	return Page{Ticket: ticket, Left: ticketUses, Life: ticketLife}, nil
}

// Attempt 先占用一次口令机会再交出飞书编号，并发提交也不会超过总次数。返回剩余次数。
func (l *Login) Attempt(ticket string) (string, int, error) {
	openID, left := "", -1
	l.tickets.use(ticket, func(p *unbound) bool {
		// 次数用完后留到自然过期，口令核对因故障没有结论时还能退回。
		if p.left > 0 {
			p.left--
			openID, left = p.openID, p.left
		}
		return true
	})
	if left < 0 {
		return "", 0, ErrTicket
	}
	return openID, left, nil
}

// Return 退回一次机会，只用于口令还没有得出结论的情况。
func (l *Login) Return(ticket string) {
	l.tickets.use(ticket, func(p *unbound) bool {
		p.left = min(p.left+1, ticketUses)
		return true
	})
}

// Void 绑定完成或口令次数用完后立即作废。
func (l *Login) Void(ticket string) { l.tickets.use(ticket, func(*unbound) bool { return false }) }

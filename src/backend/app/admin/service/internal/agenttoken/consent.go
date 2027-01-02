// 本人在网页上看短码和作决定。判断次序：总开关、登录、入职专用账号、内容、重复提交、短码、范围、个数。
package agenttoken

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
)

// requestForm 防重复的编号只能是可见的 ASCII，与其他入口一致。
var requestForm = regexp.MustCompile(`^[!-~]{1,128}$`)

// View 允许之前给本人核对的内容。
type View struct {
	Device  string    // 对方自报的电脑名字
	Channel string    // cli 或 mcp
	Started time.Time // 发起时间
	Expires time.Time // 短码失效时间
	Profile bool      // 能不能选本人资料
	Books   []Book    // 本人能进的账套
}

// Book 一个可选的账套和本人现在能读的几项。
type Book struct {
	ID     int64    // 账套编号
	Name   string   // 账套名称
	Scopes []string // 待办、组织、岗位中现在有的
}

// Choice 本人提交的决定。
type Choice struct {
	Code     string   // 短码
	Decision string   // ALLOW 或 DENY
	Scopes   []string // 允许时选的范围
	Days     uint32   // 有效天数
	BookID   int64    // 选定的账套
	Request  string   // 页面给的编号
}

// View 按短码看是哪台电脑。入职专用账号先于短码拒绝，不计输错次数。
func (s *Service) View(ctx context.Context, token, code string) (View, error) {
	if !s.Enabled() {
		return View{}, ErrDisabled
	}
	return identity.WithAgentHolder(ctx, s.auth, token, func(ctx context.Context, db *ent.Client, h identity.AgentHolder) (View, error) {
		if err := formal(ctx, db, h); err != nil {
			return View{}, err
		}
		row, err := s.logins.peek(h.Key.UserID, normal(code))
		if err != nil {
			return View{}, err
		}
		// 没有企业成员的账号连本人资料也选不了。
		books, err := choices(ctx, db, h)
		return View{Device: row.device, Channel: row.channel, Started: row.started, Expires: row.expires, Profile: h.Key.MemberID != 0, Books: books}, err
	})
}

// normal 短码不分大小写，也不计较前后的空格。
func normal(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// choices 逐个账套核出能读的几项。权限判断只有按账套的写法，个数就是本人能进的公司，不会很多。
func choices(ctx context.Context, db *ent.Client, h identity.AgentHolder) ([]Book, error) {
	books, err := h.Books(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Book, 0, len(books))
	for _, b := range books {
		// 权限按账套计算，必须用现有的同一段，账套很少。
		_, have, err := enter(ctx, db, h, b.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Book{ID: b.ID, Name: b.Name, Scopes: have})
	}
	return out, nil
}

// Decide 允许或拒绝。同一个人用同一个编号重复提交，得到第一次的结果。
func (s *Service) Decide(ctx context.Context, token string, in Choice) (string, error) {
	if !s.Enabled() {
		return "", ErrDisabled
	}
	d, err := identity.WithAgentHolder(ctx, s.auth, token, func(ctx context.Context, db *ent.Client, h identity.AgentHolder) (decision, error) {
		return s.consider(ctx, db, h, in)
	})
	if err != nil {
		return "", err
	}
	return s.logins.decide(d)
}

// consider 在只读快照里核对，决定本身在内存里生效。
func (s *Service) consider(ctx context.Context, db *ent.Client, h identity.AgentHolder, in Choice) (decision, error) {
	if err := formal(ctx, db, h); err != nil {
		return decision{}, err
	}
	d, err := in.decision(h.Key)
	if err != nil {
		return decision{}, err
	}
	// 重复提交不再查短码，也不再查范围。
	if _, found, err := s.logins.replay(d); found || err != nil {
		return d, err
	}
	if _, err = s.logins.peek(d.user, d.code); err != nil || d.grant == nil {
		return d, err
	}
	if err = permit(ctx, db, h, *d.grant); err != nil {
		return d, err
	}
	return d, room(ctx, db, h.Key, s.Now())
}

// decision 核对提交的内容。拒绝时其余几项不看。
func (in Choice) decision(k identity.AgentKey) (decision, error) {
	in.Code = normal(in.Code)
	if !requestForm.MatchString(in.Request) || in.Decision != Allow && in.Decision != Deny {
		return decision{}, ErrInvalid
	}
	d := decision{user: k.UserID, code: in.Code, request: in.Request}
	if in.Decision == Deny {
		in.Scopes, in.Days, in.BookID = nil, 0, 0
	} else {
		// 范围整理成固定次序，只是次序不同不算换内容。
		g, err := in.grant(k)
		if err != nil {
			return decision{}, err
		}
		d.grant, in.Scopes, in.BookID = &g, g.scopes, g.book
	}
	raw, err := json.Marshal(in)
	d.content = sha256.Sum256(raw)
	return d, err
}

// grant 允许的内容。只选本人资料时不记账套。
func (in Choice) grant(k identity.AgentKey) (grant, error) {
	scopes, err := sortScopes(in.Scopes)
	if err != nil || in.Days < 1 || in.Days > dayLimit {
		return grant{}, ErrInvalid
	}
	if !needsBook(scopes) {
		in.BookID = 0
	} else if in.BookID < 1 {
		return grant{}, ErrInvalid
	}
	return grant{key: k, scopes: scopes, book: in.BookID, days: int(in.Days)}, nil
}

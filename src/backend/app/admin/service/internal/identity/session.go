// 会话令牌只对当前进程有效，仓储保留账号失效版本。
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"
	"sync/atomic"
	"time"

	// 账号和访问上下文沿用底座。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

const (
	accessLifetime  = 15 * time.Minute // 短期访问窗口。
	refreshLifetime = 24 * time.Hour   // 当前登录的最长续期窗口。
)

// Tokens 是唯一离开会话管理器的令牌原文，期限以秒计。
type Tokens struct {
	Access           string // 访问令牌。
	Refresh          string // 单次续期令牌。
	ExpiresIn        int64  // 访问期限。
	RefreshExpiresIn int64  // 续期期限。
}

// session 同一次登录的两个凭据用不可逆摘要索引。
type session struct {
	entryOnly bool         // 只允许本人入职，刷新不得改变用途。
	choice    *BookContext // 每次登录独立保存所选账套。
	stamp                  // 令牌绑定签发时的身份版本。
	link      uint32       // 签发所依据的飞书绑定，口令会话为零。与 stamp 里的人员关联无关。
	userID    uint32       // 登录账号。
	tenantID  uint32       // 所属企业。
	hash      [32]byte     // 凭据变更标识。
	access    [32]byte     // 访问令牌摘要。
	refresh   [32]byte     // 续期令牌摘要。
	expires   time.Time    // 访问到期。
	deadline  time.Time    // 续期到期。
}

// Manager 管理单机会话。构造后不得复制。
type Manager struct {
	revision  atomic.Uint64         // 本进程内登录及切换的代次。
	selection bool                  // 启动时选择整合模式。
	db        *ent.Client           // 当前隔离数据源。
	key       []byte                // 部署注入的应用密钥。
	now       func() time.Time      // 服务器时间。
	mu        sync.Mutex            // 两类令牌映射的短锁。
	sessions  map[[32]byte]*session // 双令牌的摘要索引。
}

// New 由服务端注入 Ent 和平台密钥。
func New(db *ent.Client, key string) *Manager {
	return &Manager{db: db, key: []byte(key), now: time.Now, sessions: make(map[[32]byte]*session)}
}

// opaque 生成没有身份明文、独立随机的令牌原文。
func opaque() string {
	var token [32]byte
	rand.Read(token[:])
	return base64.RawURLEncoding.EncodeToString(token[:])
}

// Login 验证明文对应的协议密文和平台凭据后签发会话。
func (m *Manager) Login(ctx context.Context, username, password string) (Tokens, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	s, err := m.signIn(ctx, username, password)
	// 只接受平台有效账号。
	if err != nil {
		return Tokens{}, err
	}
	return m.publish(ctx, &s)
}

// publish 口令和飞书共用的签发段。核验身份期间账号、凭据、人员关联或绑定变化时放弃签发。
func (m *Manager) publish(ctx context.Context, s *session) (Tokens, error) {
	return m.withIdentity(ctx, s, func(a Actor) (Tokens, error) {
		s.entryOnly = a.entryOnly
		s.choice = a.Choice
		if s.choice != nil {
			s.choice.revision = m.revision.Add(1)
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		m.prune(m.now())
		return m.issue(*s), nil
	})
}

// issue 只在持有会话锁时生成并登记令牌对。
func (m *Manager) issue(s session) Tokens {
	now := m.now()
	// 续期不能延长首次登录的绝对有效期。
	if s.deadline.IsZero() {
		s.deadline = now.Add(refreshLifetime)
	}
	seconds := int64(s.deadline.Sub(now) / time.Second)
	lifetime := min(seconds, int64(accessLifetime/time.Second))
	t := Tokens{Access: opaque(), Refresh: opaque(), ExpiresIn: lifetime, RefreshExpiresIn: seconds}
	s.access, s.refresh = sha256.Sum256([]byte(t.Access)), sha256.Sum256([]byte(t.Refresh))
	s.expires = now.Add(time.Duration(lifetime) * time.Second)
	m.sessions[s.access], m.sessions[s.refresh] = &s, &s
	return t
}

// Resolve 只接受尚未失效的访问凭据，身份与成员必须实时读取。
func (m *Manager) Resolve(ctx context.Context, token string) (Actor, error) {
	return m.resolve(ctx, token, nil)
}

// resolve 范围读取和普通访问共用令牌校验，数据读取期间退出或轮换时整体丢弃。
func (m *Manager) resolve(ctx context.Context, token string, mine *scopeproof.Personal) (Actor, error) {
	k := sha256.Sum256([]byte(token))
	s := m.lookup(k)
	// 禁止续期凭据直接访问业务。
	if s == nil || s.entryOnly || s.access != k || !m.now().Before(s.expires) {
		return Actor{}, ErrUnauthenticated
	}
	actor, err := m.recheck(ctx, s, mine)
	m.mu.Lock()
	defer m.mu.Unlock()
	// 在仓储查询期间退出或轮换的会话不得再返回数据。
	if m.sessions[k] != s || !m.now().Before(s.expires) {
		return Actor{}, ErrUnauthenticated
	}
	return actor, err
}

// current 复查当前账号、凭据及企业范围，禁止缓存身份放行。
func (m *Manager) current(ctx context.Context, s *session) (Actor, error) {
	u, err := m.db.User.Query().Where(user.IDEQ(s.userID), user.StatusEQ("NORMAL"), user.DeletedAtIsNil()).Only(ctx)
	// 账号被停用或删除时拒绝所有访问。
	if err != nil {
		return Actor{}, queryError(err)
	}
	a, err := m.accountFor(ctx, u)
	// 账号或凭据已失效。
	if err != nil {
		return Actor{}, err
	}
	// 凭据变动或企业切换后必须重新登录。
	if a.signature() != s.hash || a.actor.TenantID != s.tenantID {
		return Actor{}, ErrUnauthenticated
	}
	// 放在共用链上，访问、续期、选账和签发都会核对。
	if err = m.checkLink(ctx, s); err != nil {
		return Actor{}, err
	}
	return m.forMember(ctx, a.actor)
}

// forMember 按当次有效成员关系查角色。
func (m *Manager) forMember(ctx context.Context, a Actor) (Actor, error) {
	var err error
	a.MembershipID, err = m.currentMember(ctx, a)
	// 仓储失败不可使用缓存的成员。
	if err != nil {
		return Actor{}, err
	}
	return m.roles(ctx, a)
}

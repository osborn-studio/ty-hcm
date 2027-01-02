// 个人令牌的身份依据。网页登录和令牌都换成同一种持有人，再走现有的账号、成员、代次和选账核对。
package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// AgentKey 签发个人令牌时记下的身份依据。以后每次使用都要完全相同，任何一项变了都要重新登录。
type AgentKey struct {
	TenantID uint32   // 所属企业。
	UserID   uint32   // 登录账号。
	MemberID uint32   // 企业成员，没有唯一成员时为零。
	Binding  int64    // 对应员工的绑定编号，没有绑定时为零。
	Epoch    int64    // 账号代次。
	Mark     [32]byte // 口令凭据标记，只用来比较。
}

// AgentHolder 在一次读取里核过身份的持有人。只在当次读取内有效，不能留到下一次请求。
type AgentHolder struct {
	Key     AgentKey     // 当前身份依据。
	Profile ProfileScope // 本人资料的读取范围。
	view    *Manager     // 绑定当次快照的核对器。
	actor   Actor        // 已核过账号和角色，还没有选账套。
}

// agentRead 在已核过本人的只读快照里读取。
type agentRead[T any] func(context.Context, *ent.Client, AgentHolder) (T, error)

// WithAgentHolder 网页上的持有人。入职专用会话也能进入，由调用方按 Profile.Dedicated 判断。
func WithAgentHolder[T any](ctx context.Context, m *Manager, token string, read agentRead[T]) (T, error) {
	var zero T
	k := sha256.Sum256([]byte(token))
	s := m.lookup(k)
	if s == nil || s.access != k || !m.now().Before(s.expires) {
		return zero, ErrUnauthenticated
	}
	out, err := agentSnapshot(viewer.NewSystemViewerContext(ctx), m, s, read)
	// 读取期间退出或轮换时不返回任何内容。
	if m.lookup(k) != s || !m.now().Before(s.expires) {
		return zero, ErrUnauthenticated
	}
	if err != nil {
		return zero, err
	}
	return out, nil
}

// agentSnapshot 持有人和清单在同一只读快照里读取。
func agentSnapshot[T any](ctx context.Context, m *Manager, s *session, read agentRead[T]) (T, error) {
	var zero T
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return zero, queryError(err)
	}
	defer cleanup.Finish(tx.Rollback)
	h, err := m.holderOf(ctx, tx.Client(), s)
	if err != nil {
		return zero, err
	}
	return read(ctx, tx.Client(), h)
}

// AgentHolder 按令牌记下的依据核对本人。账号停用、改口令、换了对应的员工或成员，都按没有登录处理。
func (m *Manager) AgentHolder(ctx context.Context, db *ent.Client, k AgentKey) (AgentHolder, error) {
	// 飞书绑定不写进令牌，解绑不影响已经签发的令牌。
	s := &session{userID: k.UserID, tenantID: k.TenantID, hash: k.Mark, stamp: stamp{epoch: k.Epoch, binding: k.Binding}}
	h, err := m.holderOf(viewer.NewSystemViewerContext(ctx), db, s)
	if err != nil {
		return AgentHolder{}, err
	}
	if h.Key != k {
		return AgentHolder{}, ErrUnauthenticated
	}
	return h, nil
}

// holderOf 账号、凭据、成员、绑定和代次用登录会话的同一条核对链。
func (m *Manager) holderOf(ctx context.Context, db *ent.Client, s *session) (AgentHolder, error) {
	at := m.now()
	view := &Manager{selection: m.selection, db: db, now: func() time.Time { return at }}
	a, err := view.verified(ctx, s)
	if err != nil {
		return AgentHolder{}, err
	}
	h := AgentHolder{view: view, actor: a, Profile: ProfileScope{Tenant: a.TenantID, Dedicated: a.entryOnly, At: at},
		Key: AgentKey{TenantID: a.TenantID, UserID: a.UserID, MemberID: a.MembershipID, Binding: s.binding, Epoch: a.Epoch, Mark: s.hash}}
	// 成员关系失效后绑定不再有效，按没有关联处理。
	if a.MembershipID != 0 {
		h.Profile.Binding = s.binding
	}
	return h, nil
}

// Plain 不带账套、角色和管理权的身份，只用于不看账套的读取。
func (h AgentHolder) Plain() Actor {
	a := h.actor
	return Actor{SelectionEnabled: true, Choice: &BookContext{}, Epoch: a.Epoch, UserID: a.UserID, TenantID: a.TenantID,
		MembershipID: a.MembershipID, Username: a.Username}
}

// selectable 没有开启选账、没有企业成员或入职专用账号，都没有可进的账套。
func (h AgentHolder) selectable() bool {
	return h.view.selection && h.Key.MemberID != 0 && !h.actor.entryOnly
}

// Enter 按本人现在的权限进入一个账套，与网页选账用同一套判断。进不去时返回 ErrBookForbidden。
func (h AgentHolder) Enter(ctx context.Context, book int64) (Actor, error) {
	if book < 1 || !h.selectable() {
		return Actor{}, ErrBookForbidden
	}
	a, err := h.view.choose(ctx, h.actor, &session{choice: &BookContext{id: book}})
	if err != nil {
		return Actor{}, err
	}
	// 没有资格时 choose 会作废这次选择并清空账套。
	if a.BookID != book || !a.ContextCurrent() {
		return Actor{}, ErrBookForbidden
	}
	return a, nil
}

// Books 本人现在能进的账套，与网页选账的候选相同。
func (h AgentHolder) Books(ctx context.Context) ([]BookOption, error) {
	if !h.selectable() {
		return nil, nil
	}
	a := h.actor
	err := h.view.options(ctx, &a)
	return a.Books, err
}

// AgentKeyOf 管理员查看时，取指定账号现在的身份依据。账号不能使用时返回假，此时旧令牌全部无效。
func (m *Manager) AgentKeyOf(ctx context.Context, db *ent.Client, tenantID, userID uint32) (AgentKey, bool, error) {
	at := m.now()
	view := &Manager{db: db, now: func() time.Time { return at }}
	k, err := view.currentKey(viewer.NewSystemViewerContext(ctx), tenantID, userID)
	if errors.Is(err, ErrUnauthenticated) {
		return AgentKey{}, false, nil
	}
	return k, err == nil, err
}

// currentKey 账号条件与登录相同。
func (m *Manager) currentKey(ctx context.Context, tenantID, userID uint32) (AgentKey, error) {
	a, err := m.linkedAccount(ctx, tenantID, userID)
	if err != nil {
		return AgentKey{}, err
	}
	version, err := m.loadStamp(ctx, userID)
	if err != nil {
		return AgentKey{}, err
	}
	member, err := m.currentMember(ctx, a.actor)
	return AgentKey{TenantID: tenantID, UserID: userID, MemberID: member, Binding: version.binding, Epoch: version.epoch, Mark: a.signature()}, err
}

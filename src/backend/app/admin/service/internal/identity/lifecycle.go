// 失效版本、人员关联和令牌对的原子轮换。
package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	// 授权与绑定的原子复核。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// stamp 是签发会话时的身份版本。
type stamp struct {
	epoch   int64 // 整账号停用、解绑和换绑的失效版本。
	binding int64 // 未绑定人员时为零。
}

// loadStamp 核对当前关联和整账号失效版本。账号 ID 由已核验用户提供。
func (m *Manager) loadStamp(ctx context.Context, uid uint32) (stamp, error) {
	row, err := m.db.HcmAccountEpoch.Get(ctx, int64(uid))
	// 版本缺失时不得签发。
	if err != nil {
		return stamp{}, queryError(err)
	}
	// 初始有效版本从一开始。
	if row.Version < 1 {
		return stamp{}, ErrUnauthenticated
	}
	binding, err := m.boundPerson(ctx, uid)
	return stamp{epoch: row.Version, binding: binding}, err
}

// boundPerson 返回当前有效人员绑定。初始化账号可以没有绑定。
func (m *Manager) boundPerson(ctx context.Context, uid uint32) (int64, error) {
	ids, err := m.db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDEQ(int64(uid)),
		hcmpersonbinding.EndedAtIsNil(), hcmpersonbinding.BoundAtLTE(m.now())).Limit(2).IDs(ctx)
	// 当前关联不能有歧义。
	if err != nil {
		return 0, queryError(err)
	}
	// 重复关联不能擅自选取。
	if len(ids) > 1 {
		return 0, ErrUnauthenticated
	}
	// 系统管理员可以尚未关联人员。
	if len(ids) == 0 {
		return 0, nil
	}
	return ids[0], nil
}

// recheck 每次访问和续期均重新验证账号、成员和身份版本。
func (m *Manager) recheck(ctx context.Context, s *session, mine *scopeproof.Personal) (Actor, error) {
	// 系统查询只用于凭会话已绑定账号重验身份，不暴露给业务调用者。
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	// 当前角色、范围、人员关联及账号代次在同一个只读快照中核验。
	if err != nil {
		return Actor{}, queryError(err)
	}
	defer cleanup.Finish(tx.Rollback)
	at := m.now()
	// 局部读取器不复制会话互斥锁，也不改变其他请求的时间源。
	view := &Manager{selection: m.selection, db: tx.Client(), now: func() time.Time { return at }}
	// 本人查询沿用同一凭据与完整核权，授权和日期不分两次获取。
	if mine != nil {
		return view.personal(ctx, s, mine)
	}
	return view.snapshot(ctx, s)
}

// snapshot 只在本次只读事务中比较身份，禁止跨多个授权时刻拼接。
func (m *Manager) snapshot(ctx context.Context, s *session) (Actor, error) {
	a, err := m.verified(ctx, s)
	// 身份无效时不再核对选择。
	if err != nil {
		return Actor{}, err
	}
	// 专号从不进入账套候选计算，连唯一账套也不得自动选中。
	if a.entryOnly {
		return Actor{entryOnly: true}, nil
	}
	return m.choose(ctx, a, s)
}

// verified 共享账号、成员、凭据、绑定及身份代次复核。
func (m *Manager) verified(ctx context.Context, s *session) (Actor, error) {
	a, err := m.current(ctx, s)
	// 账号不可用时不返回成员。
	if err != nil {
		return Actor{}, err
	}
	current, err := m.loadStamp(ctx, s.userID)
	// 拒绝已换绑或被整账号撤销的权限。
	if err != nil {
		return Actor{}, err
	}
	// 换绑后不得续接原会话。
	if current != s.stamp {
		return Actor{}, ErrUnauthenticated
	}
	// 固定本次请求持有的版本，禁止写事务改用新身份。
	a.Epoch = current.epoch
	return m.entryPurpose(ctx, a, s)
}

// Logout 当前访问令牌及配对续期凭据同步删除。
func (m *Manager) Logout(ctx context.Context, token string) error {
	k := sha256.Sum256([]byte(token))
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[k]
	// 不允许使用续期令牌发起退出。
	if s == nil || s.access != k {
		return ErrUnauthenticated
	}
	s.choice.retire()
	m.remove(s)
	return nil
}

// remove 仅持锁调用，两个索引成对删除。
func (m *Manager) remove(s *session) {
	delete(m.sessions, s.access)
	delete(m.sessions, s.refresh)
}

// prune 签发时回收过期记录，不启动额外后台协程。
func (m *Manager) prune(now time.Time) {
	// 续期窗口也到期后才可移除整对令牌。
	for _, s := range m.sessions {
		// 清理整对凭据。
		if !now.Before(s.deadline) {
			s.choice.retire()
			m.remove(s)
		}
	}
}

// lookup 会话记录写入后不可变，允许在解锁后读取。
func (m *Manager) lookup(k [32]byte) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[k]
}

// Refresh 使用一次性刷新凭据，数据库读写不持有内存锁。
func (m *Manager) Refresh(ctx context.Context, refresh string) (Tokens, error) {
	k := sha256.Sum256([]byte(refresh))
	s := m.lookup(k)
	// 先核对种类与截止时刻。
	if s == nil || s.refresh != k || !m.now().Before(s.deadline) {
		return Tokens{}, ErrUnauthenticated
	}
	// 轮换与停用、解绑、换绑通过同一失效行排序。
	return m.withIdentity(ctx, s, func(Actor) (Tokens, error) { return m.rotate(k, s) })
}

// withIdentity 等待写事务完成后读取最新身份，持有共享锁直至令牌对发布完毕。
// 事务本身只读，内存锁仅在发布时获取。普通接口仍由 recheck 重读授权快照。
func (m *Manager) withIdentity(ctx context.Context, s *session, issue func(Actor) (Tokens, error)) (Tokens, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := m.db.Tx(ctx)
	if err != nil {
		return Tokens{}, queryError(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 在数据库锁内验证选择，最后才持有会话锁。
	if err = m.lockSelection(ctx, tx, s); err != nil {
		return Tokens{}, err
	}
	at := m.now()
	view := &Manager{selection: m.selection, db: tx.Client(), now: func() time.Time { return at }}
	a, err := view.snapshot(ctx, s)
	if err != nil {
		return Tokens{}, err
	}
	return issue(a)
}

// rotate 持锁提交轮换，整个过程不涉及外部依赖。
func (m *Manager) rotate(k [32]byte, s *session) (Tokens, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 竞争刷新及退出只允许第一次操作提交。
	if m.sessions[k] != s || s.deadline.Sub(m.now()) < time.Second {
		return Tokens{}, ErrUnauthenticated
	}
	m.remove(s)
	return m.issue(*s), nil
}

// checkAndLock 与账号变更的排他锁互斥，取得共享锁后复核登录时身份。
func checkAndLock(ctx context.Context, tx *ent.Tx, s *session) error {
	row, err := tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(s.userID))).Modify(func(q *entsql.Selector) {
		if q.Dialect() == dialect.Postgres {
			q.ForShare()
		}
	}).Only(ctx)
	if err != nil {
		return queryError(err)
	}
	if row.Version != s.epoch {
		return ErrUnauthenticated
	}
	return nil
}

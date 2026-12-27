// 选账模式仅由整合装配开启，选定值归属单次登录。
package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	// 账号锁后复核企业权限，状态只由服务端维护。
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
)

var (
	// ErrBookForbidden 请求的目标不属于当前可办范围。
	ErrBookForbidden = errors.New("BOOK_FORBIDDEN")
	// ErrBookUnavailable 候选读取失败时可重试，不能视作没有授权。
	ErrBookUnavailable = errors.New("BOOK_UNAVAILABLE")
)

// BookOption 仅暴露当前账号可以选择的账套。
type BookOption struct {
	ID    int64  // 账套稳定标识。
	Name  string // 展示名称。
	Admin bool   // 有效管理资格，独立于业务权限。
}

// BookContext 续期共享原上下文，切换时永久作废旧上下文。
type BookContext struct {
	revision uint64      // 发布前由会话管理器设置。
	id       int64       // 只在签发时写入。
	retired  atomic.Bool // 撤销与切换并发时单向失效。
}

// Current 业务事务可在持锁复核后检查本次登录是否已切换。
func (c *BookContext) Current(id int64) bool {
	return c != nil && id > 0 && c.id == id && !c.retired.Load()
}

// Revision 仅供进程内未提交的预览区分不同登录及选择。
func (c *BookContext) Revision() uint64 {
	if c == nil {
		return 0
	}
	return c.revision
}

// retire 支持旧模式和首次登录尚未生成选账凭据的情形。
func (c *BookContext) retire() {
	if c != nil {
		c.retired.Store(true)
	}
}

// ContextCurrent 整合模式不能在待选、撤权或切换后沿用旧权限。
func (a Actor) ContextCurrent() bool {
	return !a.SelectionEnabled || a.Choice.Current(a.BookID)
}

// EnableBookSelection 仅在启动装配时配置，保留原单账套服务。
func (m *Manager) EnableBookSelection() { m.selection = true }

// SelectBook 只有当前访问凭据可发起切换，锁内再次确认目标仍在候选中。
func (m *Manager) SelectBook(ctx context.Context, token string, bookID int64) (Tokens, error) {
	if !m.selection || bookID < 1 {
		return Tokens{}, ErrBookForbidden
	}
	key := sha256.Sum256([]byte(token))
	s := m.lookup(key)
	if s == nil || s.entryOnly || s.access != key || !m.now().Before(s.expires) {
		return Tokens{}, ErrUnauthenticated
	}
	// 不依赖浏览器传回的角色或权限，目标仅用来匹配当前候选。
	return m.withIdentity(ctx, s, func(a Actor) (Tokens, error) {
		if !slices.ContainsFunc(a.Books, func(b BookOption) bool { return b.ID == bookID }) {
			return Tokens{}, ErrBookForbidden
		}
		return m.switchBook(s, bookID)
	})
}

// switchBook 登录截止不变，原令牌对与原上下文同时失效。
func (m *Manager) switchBook(s *session, id int64) (Tokens, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if m.sessions[s.access] != s || !now.Before(s.expires) || s.deadline.Sub(now) < time.Second {
		return Tokens{}, ErrUnauthenticated
	}
	next := *s
	next.choice = &BookContext{id: id, revision: m.revision.Add(1)}
	s.choice.retire()
	m.remove(s)
	return m.issue(next), nil
}

// lockSelection 在账号锁之后取得企业授权共享锁，和目录、分配变更保持相同顺序。
func (m *Manager) lockSelection(ctx context.Context, tx *ent.Tx, s *session) error {
	if err := checkAndLock(ctx, tx, s); err != nil || !m.selection {
		return err
	}
	// PostgreSQL 的企业授权锁必须真实存在，SQLite 的隔离内存连接不支持行锁。
	required := false
	rows, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(s.tenantID))).Modify(func(q *sql.Selector) {
		if q.Dialect() == dialect.Postgres {
			required = true
			q.ForShare()
		}
	}).All(ctx)
	if err != nil || required && len(rows) != 1 {
		return ErrBookUnavailable
	}
	return nil
}

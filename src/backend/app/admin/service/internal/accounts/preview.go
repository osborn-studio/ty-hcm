// 账号预览使用短期单机票据。重启后未确认的操作需重做预览，已提交的操作由数据库回放。
package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"sync"
	"time"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Store 复用授权事务与现有口令算法。
type Store struct {
	access *roles.Store         // 授权入口
	auth   *identity.Manager    // 平台身份
	mu     sync.Mutex           // 预览并发保护
	drafts map[[32]byte]pending // 临时摘要索引
}

// New 由 Wire 在本进程创建。
func New(access *roles.Store, auth *identity.Manager) *Store {
	return &Store{access: access, auth: auth, drafts: make(map[[32]byte]pending)}
}

// Confirm 只接受票据和原请求定位信息。
type Confirm struct {
	ID         uint32 // 新建时为零
	Action     string // 办理动作
	RequestKey string // 重放请求键
	Ticket     string // 不透明确认凭据
}

// Impact 由后端提供受影响范围并在确认时再次比较。
type Impact struct {
	GuardVersion       int64  // 配置版本
	Action             string // 动作
	Username           string // 登录名
	Realname           string // 姓名
	Status             string // 目标状态
	PreviousPerson     string // 原人员
	NextPerson         string // 新人员
	NextName           string // 经复核的名称
	Assignments        int64  // 终止的分配
	Delegations        int64  // 终止的委托
	InvalidateSessions bool   // 旧会话全部失效
	PreservesAdmin     bool   // 首次核验本人后保留原管理分配
}

// pending 冻结预览所需的最小信息，禁止保存明文或可逆口令。
type pending struct {
	Actor          roles.Actor            // 预览身份及范围
	Input          Change                 // 原始意图
	Person         Person                 // 事前核准
	Hash           string                 // 仅开户时含 BCrypt
	View           Impact                 // 已展示的影响
	Member         uint32                 // 复核成员
	Binding        int64                  // 原关联版本标识
	Admin          accountwrite.FirstLink // 首次关联时锁定的原分配和范围
	ManagerVersion string                 // 本账套管理人核准目录版本
	Coverage       [sha256.Size]byte      // 已核验的完整管理时段摘要
	Created        bool                   // 本次事务刚开的账号，不能同时关联人员
	Review         *Review                // 已由两位管理员核对，空值为单人办理
	Until          time.Time              // 过期时刻
}

// remember 缓存有界。请求确认只保存随机票据的摘要。
func (s *Store) remember(p pending) (Confirm, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for key, v := range s.drafts {
		if !v.Until.After(now) {
			delete(s.drafts, key)
		}
	}
	if len(s.drafts) >= 4096 {
		return Confirm{}, ErrConflict
	}
	p.Until = now.Add(10 * time.Minute)
	c := Confirm{ID: p.Input.ID, Action: p.Input.Action, RequestKey: p.Input.RequestKey, Ticket: rand.Text()}
	s.drafts[sha256.Sum256([]byte(c.Ticket))] = p
	return c, nil
}

// lookup 更换身份、账套、动作、目标或请求键都不能使用原预览。
func (s *Store) lookup(a roles.Actor, c Confirm) (pending, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.drafts[sha256.Sum256([]byte(c.Ticket))]
	i := p.Input
	return p, ok && p.Until.After(time.Now()) && p.Actor == a && i.ID == c.ID && i.Action == c.Action && i.RequestKey == c.RequestKey
}

// forget 成功提交后清除临时内容。响应丢失时仅回读同一已受理请求。
func (s *Store) forget(c Confirm) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.drafts, sha256.Sum256([]byte(c.Ticket)))
}

// coverage 逐一比较受影响账套的所有已知当前和将来时段。
func coverage(before []continuity.Window, tenant, user uint32, now time.Time) error {
	remaining := make([]continuity.Window, 0, len(before))
	affected := map[string]bool{}
	for _, w := range before {
		if w.TenantID == tenant && w.UserID == user {
			affected[w.Scope] = true
		} else {
			remaining = append(remaining, w)
		}
	}
	for key := range affected {
		if !continuity.CanChange(continuity.Scope{TenantID: tenant, Key: key}, now, before, remaining) {
			return ErrLastAdmin
		}
	}
	return nil
}

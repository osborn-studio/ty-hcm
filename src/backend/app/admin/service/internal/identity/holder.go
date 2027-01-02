// 持有人定位用于飞书登录的沿用判断和本人解绑，待入职专用会话同样可用。
package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/pkg/entgo/viewer"
)

// Holder 当前访问令牌属于谁。只用于定位账号，不带角色和账套，不能用来判断业务权限。
type Holder struct {
	TenantID uint32 // 所属企业。
	UserID   uint32 // 登录账号。
	MemberID uint32 // 企业成员，没有唯一成员时为零。
	Epoch    int64  // 账号代次。
	Username string // 登录名，限速按它计数。
	Feishu   bool   // 会话由飞书绑定签发，解绑后会立即失效。
}

// Holder 按访问令牌找出持有人。核对内容与普通请求相同，只是不要求先选账套。
func (m *Manager) Holder(ctx context.Context, token string) (Holder, error) {
	k := sha256.Sum256([]byte(token))
	s := m.lookup(k)
	// 续期令牌和已到期的访问令牌都不能用来定位。
	if s == nil || s.access != k || !m.now().Before(s.expires) {
		return Holder{}, ErrUnauthenticated
	}
	a, err := m.holderSnapshot(ctx, s)
	if err != nil {
		return Holder{}, err
	}
	// 读取期间退出或轮换的令牌不再有效。
	if m.lookup(k) != s || !m.now().Before(s.expires) {
		return Holder{}, ErrUnauthenticated
	}
	return Holder{TenantID: a.TenantID, UserID: a.UserID, MemberID: a.MembershipID, Epoch: a.Epoch, Username: a.Username, Feishu: s.link != 0}, nil
}

// holderSnapshot 在同一只读快照内核对账号、凭据、人员关联、代次和来源绑定。
func (m *Manager) holderSnapshot(ctx context.Context, s *session) (Actor, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Actor{}, queryError(err)
	}
	defer cleanup.Finish(tx.Rollback)
	return (&Manager{db: tx.Client(), now: m.now}).verified(ctx, s)
}

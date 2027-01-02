// 口令核对与签发会话分开，供绑定和解绑在自己的事务内确认本人。
package identity

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// Proof 口令已经核对、但没有签发会话的账号。只在本次请求内使用，不能换成令牌。
type Proof struct {
	s session // 核对口令时的账号、凭据摘要和代次。
}

// UserID 口令对应的账号。
func (p Proof) UserID() uint32 { return p.s.userID }

// TenantID 账号所属企业。
func (p Proof) TenantID() uint32 { return p.s.tenantID }

// Prove 按口令登录的同一规则核对账号和口令，不签发会话，也不影响已有会话。
func (m *Manager) Prove(ctx context.Context, username, password string) (Proof, error) {
	s, err := m.signIn(viewer.NewSystemViewerContext(ctx), username, password)
	if err != nil {
		return Proof{}, err
	}
	return Proof{s: s}, nil
}

// Recheck 在调用方事务内复核。调用方须先锁住账号代次行，核对口令之后的停用、改口令和换绑都会在这里被发现。
func (m *Manager) Recheck(ctx context.Context, tx *ent.Tx, p Proof) (Holder, error) {
	a, err := (&Manager{db: tx.Client(), now: m.now}).verified(viewer.NewSystemViewerContext(ctx), &p.s)
	if err != nil {
		return Holder{}, err
	}
	return Holder{TenantID: a.TenantID, UserID: a.UserID, MemberID: a.MembershipID, Epoch: a.Epoch, Username: a.Username}, nil
}

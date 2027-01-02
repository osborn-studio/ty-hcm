// 飞书会话由绑定记录签发，签发后与口令会话共用同一条复查链。
package identity

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// feishuProvider 绑定记录的平台前缀，其后是应用编号摘要，用来区分测试和正式应用。
const feishuProvider = "feishu-"

// LoginFeishu 按企业内的绑定记录签发会话，不经口令。调用方必须已向飞书核实本人身份，这里只认绑定和账号。
func (m *Manager) LoginFeishu(ctx context.Context, tenantID, linkID uint32) (Tokens, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	s, err := m.feishuSession(ctx, tenantID, linkID)
	// 绑定或账号不可用时不进入签发。
	if err != nil {
		return Tokens{}, err
	}
	return m.publish(ctx, &s)
}

// feishuSession 只有先查绑定才知道该锁哪个账号，所以这里的结果可能在等锁时过期，签发前由 checkLink 在锁内重查。
func (m *Manager) feishuSession(ctx context.Context, tenantID, linkID uint32) (session, error) {
	link, err := m.db.UserCredential.Query().Where(activeLink(tenantID, linkID)...).Only(ctx)
	// 绑定不存在或已失效。
	if err != nil {
		return session{}, queryError(err)
	}
	// 代次先于账号读取，其后推进代次的停用和换绑都会在锁内被发现。
	version, err := m.loadStamp(ctx, *link.UserID)
	if err != nil {
		return session{}, err
	}
	a, err := m.linkedAccount(ctx, tenantID, *link.UserID)
	// 账号、企业或口令记录不可用。
	if err != nil {
		return session{}, err
	}
	return session{link: link.ID, userID: a.actor.UserID, tenantID: a.actor.TenantID, hash: a.signature(), stamp: version}, nil
}

// linkedAccount 账号条件与口令登录相同，并要求与绑定同属一个企业。
func (m *Manager) linkedAccount(ctx context.Context, tenantID, userID uint32) (account, error) {
	u, err := m.db.User.Query().Where(user.IDEQ(userID), user.TenantIDEQ(tenantID),
		user.DeletedAtIsNil(), user.StatusEQ(user.StatusNormal)).Only(ctx)
	// 账号已停用、删除或属于其他企业。
	if err != nil {
		return account{}, queryError(err)
	}
	return m.accountFor(ctx, u)
}

// checkLink 核对会话的来源绑定仍有效并属于本账号。解绑不推进代次，只能靠这里让飞书会话失效。
func (m *Manager) checkLink(ctx context.Context, s *session) error {
	// 口令会话没有来源绑定，不增加查询。
	if s.link == 0 {
		return nil
	}
	_, err := m.db.UserCredential.Query().Where(activeLink(s.tenantID, s.link)...).
		Where(usercredential.UserIDEQ(s.userID)).OnlyID(ctx)
	// 查不到即已解绑，数据源故障仍按不可用返回。
	if err != nil {
		return queryError(err)
	}
	return nil
}

// activeLink 签发和复查共用同一组条件，避免两处对有效绑定的认定不一致。所属账号可为空，在此排除。
func activeLink(tenantID, linkID uint32) []predicate.UserCredential {
	return []predicate.UserCredential{
		usercredential.IDEQ(linkID), usercredential.TenantIDEQ(tenantID), usercredential.UserIDNotNil(),
		usercredential.IdentityTypeEQ(usercredential.IdentityTypeEnterpriseSso),
		usercredential.CredentialTypeEQ(usercredential.CredentialTypeSsoToken),
		usercredential.ProviderHasPrefix(feishuProvider),
		usercredential.StatusEQ(usercredential.StatusEnabled), usercredential.DeletedAtIsNil(),
	}
}

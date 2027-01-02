// 绑定记录存在平台凭据表，一条记录把一个飞书编号对应到一个 HR 账号。
package feishu

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// Links 只读写当前应用、当前企业的绑定记录。
type Links struct {
	db       *ent.Client // 平台数据源。
	tenant   uint32      // HR 企业。
	provider string      // 含应用编号摘要的平台标识。
}

// Link 一条有效绑定的定位信息，不含飞书编号。
type Link struct {
	ID     uint32 // 绑定记录编号。
	UserID uint32 // HR 账号。
}

// active 有效绑定的条件。平台标识要求完全相同，测试应用的绑定不能用于正式应用。
func (s *Links) active() []predicate.UserCredential {
	return []predicate.UserCredential{
		cred.TenantIDEQ(s.tenant), cred.ProviderEQ(s.provider), cred.UserIDNotNil(),
		cred.IdentityTypeEQ(cred.IdentityTypeEnterpriseSso), cred.CredentialTypeEQ(cred.CredentialTypeSsoToken),
		cred.StatusEQ(cred.StatusEnabled), cred.DeletedAtIsNil(),
	}
}

// Find 按飞书编号查有效绑定。没有绑定时第二个返回值为假，不说明系统里有没有这个人。
func (s *Links) Find(ctx context.Context, openID string) (Link, bool, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	row, err := s.db.UserCredential.Query().Where(s.active()...).Where(cred.ProviderAccountIDEQ(openID)).Only(ctx)
	if ent.IsNotFound(err) {
		return Link{}, false, nil
	}
	if err != nil {
		return Link{}, false, err
	}
	return Link{ID: row.ID, UserID: *row.UserID}, true, nil
}

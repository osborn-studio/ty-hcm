// 已有管理账号和账套只核实并关联，不更新口令、不延长资格、不创建第二名首管。
package provision

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/identity"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// oldBook 必须为同一企业已核准的原始账套，不能由平台开通人重设业务权限。
func (s *opening) oldBook(ctx context.Context) error {
	in := s.in
	book, err := s.tx.HcmBook.Query().Where(hcmbook.ID(in.InitialBookID), hcmbook.TenantID(s.result.TenantID),
		hcmbook.Code(in.BookCode), hcmbook.Name(in.BookName), hcmbook.TimeZone(in.TimeZone), hcmbook.Status("ENABLED")).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	subject, err := s.originalAdmin(ctx)
	if err != nil {
		return err
	}
	if err = s.verifyLoginMethod(ctx); err != nil {
		return err
	}
	if err = s.verifyAuthority(ctx, subject); err != nil {
		return err
	}
	s.result.AdminUserID, s.result.InitialBookID = int64(subject.UserID), book.ID
	return nil
}

// originalAdmin 核验原始账号、登录名和平台有效成员。多个候选都不可用。
func (s *opening) originalAdmin(ctx context.Context) (adminscope.Subject, error) {
	in, now := s.in, s.now
	a := adminscope.Subject{UserID: in.AdminUserID, TenantID: in.TenantID}
	_, err := s.tx.User.Query().Where(user.ID(a.UserID), user.TenantID(a.TenantID), user.Username(in.Username),
		user.Realname(in.AdminName), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil(),
		user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(now))).OnlyID(ctx)
	if err != nil {
		return a, err
	}
	a.MembershipID, err = s.tx.Membership.Query().Where(membership.TenantID(a.TenantID), membership.UserID(a.UserID),
		membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(), membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now))).OnlyID(ctx)
	if err != nil {
		return a, err
	}
	a.RoleID, err = s.tx.Role.Query().Where(role.TenantID(a.TenantID), role.IsProtected(true), role.TypeEQ(role.TypeTenant),
		role.Code("platform:admin"), role.StatusEQ(role.StatusOn), role.DeletedAtIsNil()).OnlyID(ctx)
	return a, err
}

// verifyAuthority 以当前实际管理范围作为最终依据，不从管理员角色名推导管理资格。
func (s *opening) verifyAuthority(ctx context.Context, a adminscope.Subject) error {
	now := s.now
	_, err := s.tx.MembershipRole.Query().Where(membershiprole.TenantID(a.TenantID), membershiprole.MembershipID(a.MembershipID),
		membershiprole.RoleID(a.RoleID), membershiprole.StatusEQ(membershiprole.StatusActive), membershiprole.DeletedAtIsNil(),
		membershiprole.Or(membershiprole.StartAtIsNil(), membershiprole.StartAtLTE(now)),
		membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(now))).OnlyID(ctx)
	if err != nil {
		return err
	}
	books, err := adminscope.Active(ctx, s.tx.Client(), a, now)
	if err != nil {
		return err
	}
	for _, book := range books {
		if book.ID == s.in.InitialBookID {
			return nil
		}
	}
	return ErrReview
}

// verifyLoginMethod 原首管已失去登录资格时，禁止补根后声称开通成功。
func (s *opening) verifyLoginMethod(ctx context.Context) error {
	in := s.in
	a := identity.Actor{TenantID: in.TenantID, UserID: in.AdminUserID, Username: in.Username}
	err := identity.CheckCredential(ctx, s.tx.Client(), a)
	if errors.Is(err, identity.ErrUnauthenticated) {
		return errAdminReview
	}
	return err
}

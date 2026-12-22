// 初次开通建立新的客户边界及首管，不使用开发库单企业初始化的固定名称或编号。
package provision

import (
	"context"

	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// enterprise 集团和单体沿用 Holo 公司节点，企业类型只由开通记录区分。
func (s *opening) enterprise(ctx context.Context) error {
	if s.in.TenantID != 0 {
		return s.existing(ctx)
	}
	if err := s.vacant(ctx); err != nil {
		return err
	}
	in := s.in
	t, err := s.tx.Tenant.Create().SetCode(in.CustomerKey).SetName(in.Name).SetStatus("ON").SetAuditStatus("APPROVED").Save(ctx)
	if err != nil {
		return err
	}
	s.result.TenantID = int64(t.ID)
	return s.newRoot(ctx)
}

// newRoot 顶层组织只维护一次企业资料，不重复建品牌节点或第二棵树。
func (s *opening) newRoot(ctx context.Context) error {
	root, err := s.tx.OrgUnit.Create().SetTenantID(uint32(s.result.TenantID)).SetCode(s.in.CustomerKey).
		SetName(s.in.Name).SetStatus("ON").SetType("COMPANY").Save(ctx)
	if err == nil {
		s.result.RootOrgID = int64(root.ID)
	}
	return err
}

// initialBook 管理资格严格沿用已核准的首管授权服务，不授予工资或业务审批权。
func (s *opening) initialBook(ctx context.Context) error {
	if s.in.InitialBookID > 0 {
		return s.oldBook(ctx)
	}
	if s.in.TenantID != 0 {
		if err := s.emptyCustomer(ctx); err != nil {
			return err
		}
	}
	return s.newBook(ctx)
}

// newBook 首管账号、受保护预设、账套和管理授权不可拆分提交。
func (s *opening) newBook(ctx context.Context) error {
	in := s.in
	a, err := s.account(ctx)
	if err != nil {
		return err
	}
	rid, err := localdb.BindInTx(ctx, s.tx, a)
	if err != nil {
		return err
	}
	s.result.AdminUserID = int64(a.UserID)
	s.result.InitialBookID, err = adminseed.Create(ctx, s.tx, adminseed.Input{TenantID: a.TenantID, UserID: a.UserID,
		MembershipID: a.MembershipID, RoleID: rid, Code: in.BookCode, Name: in.BookName, TimeZone: in.TimeZone,
		From: in.From, Until: in.Until, Evidence: in.Evidence})
	return err
}

// account 沿用平台账号凭据和企业成员模型，首管独立核准不代建员工档案。
func (s *opening) account(ctx context.Context) (localdb.Account, error) {
	a := localdb.Account{TenantID: uint32(s.result.TenantID)}
	u, err := s.tx.User.Create().SetTenantID(a.TenantID).SetUsername(s.in.Username).SetRealname(s.in.AdminName).Save(ctx)
	if err != nil {
		return a, err
	}
	a.UserID = u.ID
	if err = s.credential(ctx, a); err != nil {
		return a, err
	}
	m, err := s.tx.Membership.Create().SetTenantID(a.TenantID).SetUserID(a.UserID).SetIsPrimary(true).Save(ctx)
	if err == nil {
		a.MembershipID = m.ID
	}
	return a, err
}

// credential 使用平台同一 BCrypt 实现，凭据和身份失效版本同事务建立。
func (s *opening) credential(ctx context.Context, a localdb.Account) error {
	hash, err := password.NewBCryptCrypto().Encrypt(s.in.Password)
	if err != nil {
		return ErrInvalid
	}
	err = s.tx.UserCredential.Create().SetTenantID(a.TenantID).SetUserID(a.UserID).SetIdentifier(s.in.Username).
		SetIsPrimary(true).SetCredential(hash).Exec(ctx)
	if err != nil {
		return err
	}
	return s.tx.HcmAccountEpoch.Create().SetID(int64(a.UserID)).Exec(ctx)
}

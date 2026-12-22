// 增开账套仅供开账服务在独立批准和企业写锁内调用。
package adminseed

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/memberwrite"
)

// Opener 经开账流程核验的实际操作者，独立于首管。
type Opener struct {
	UserID   uint32 // 办理账号
	MemberID uint32 // 办理成员
	Epoch    int64  // 身份代次
}

// Extend 复用首管授权，仅为已有核准企业增开，不替换初始管理员。
func Extend(ctx context.Context, tx *ent.Tx, in Input, by Opener) (int64, error) {
	if tx == nil || by.UserID == 0 || by.MemberID == 0 || by.Epoch < 1 {
		return 0, ErrInvalid
	}
	loc, err := in.validate()
	if err != nil {
		return 0, err
	}
	s := &seeding{tx: tx, in: in, loc: loc, opener: &by}
	id, err := s.run(ctx)
	return id, failed(err)
}

// existing 验证企业已存在首个账套，首管角色投影随分配写入。
func (s *seeding) existing(ctx context.Context) error {
	ok, err := s.tx.HcmBook.Query().Where(hcmbook.TenantID(int64(s.in.TenantID)), hcmbook.Status("ENABLED")).Exist(ctx)
	return require(ok, err)
}

// assignedBy 区分受控初始化与独立开账。
func (s *seeding) assignedBy() int64 {
	if s.opener != nil {
		return int64(s.opener.UserID)
	}
	return int64(s.in.UserID)
}

// operatorKey 写入操作人身份与代次。
func (s *seeding) operatorKey() string {
	if op := s.opener; op != nil {
		return fmt.Sprintf("%d/%d/%d", op.UserID, op.MemberID, op.Epoch)
	}
	return actorKey(s.in, s.epoch)
}

// project 受控开通前已关联首管，增开依据全部有效分配计算唯一投影。
func (s *seeding) project(ctx context.Context) error {
	if s.opener == nil {
		return nil
	}
	a := s.assignment
	return memberwrite.SyncManagement(ctx, s.tx, memberwrite.Input{TenantID: a.TenantID, BookID: a.BookID,
		MembershipID: a.MembershipID, RoleID: a.RoleID, ActorID: s.assignedBy(), At: s.now})
}

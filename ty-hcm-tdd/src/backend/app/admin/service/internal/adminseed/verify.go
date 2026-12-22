// 受控初始管理身份的核验：企业、账号、成员、管理员预设、平台关系、无现有账套及企业配置控制行。
package adminseed

import (
	"context"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// adminCode 系统管理员预设的稳定编码，管理能力只由该编码的受保护预设承担。
const adminCode = "platform:admin"

// verify 在写入前核验全部前置条件，并取得锁内的核验时刻和企业配置版本。
func (s *seeding) verify(ctx context.Context) error {
	// 与其他配置写入保持相同锁顺序：先账号失效行，后企业控制行。
	if err := s.loadEpoch(ctx); err != nil {
		return err
	}
	version, err := s.lockGuard(ctx)
	// 控制行不可用时不能判断身份有效性。
	if err != nil {
		return err
	}
	now, err := s.clock(ctx)
	// 时钟无法确认时不判断成员和平台关系的有效期。
	if err != nil {
		return err
	}
	s.version, s.now = version, now
	return s.checkIdentity(ctx)
}

// checkIdentity 依次核对企业账号成员、管理员预设、平台关系以及企业尚无账套。
func (s *seeding) checkIdentity(ctx context.Context) error {
	steps := []func(context.Context) error{s.checkAccount, s.checkAdmin, s.checkLink, s.checkVacant}
	if s.opener != nil {
		steps = []func(context.Context) error{s.checkAccount, s.checkAdmin, s.existing}
	}
	// 每一步都是独立的前置条件，任一不成立即停止。
	for _, step := range steps {
		// 不吞掉任何一步的错误。
		if err := step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// loadEpoch 以共享锁读取账号失效版本，作为操作者稳定标识中的身份代次。
func (s *seeding) loadEpoch(ctx context.Context) error {
	e, err := s.tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(s.in.UserID))).Modify(sharedRow).Only(ctx)
	// 读取失败时不保留旧值。
	if err != nil {
		return err
	}
	s.epoch = e.Version
	return nil
}

// lockGuard 锁定企业配置控制行并读取当前版本。
func (s *seeding) lockGuard(ctx context.Context) (int64, error) {
	row, err := s.tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(s.in.TenantID))).Modify(exclusiveRow).Only(ctx)
	// 控制行缺失说明企业尚未完成预设初始化，由调用方按无权处理，本包不代建。
	if err != nil {
		return 0, err
	}
	return row.Version, nil
}

// exclusiveRow PostgreSQL 对企业控制行加排他锁，SQLite 用例不附加子句。
func exclusiveRow(q *sql.Selector) {
	// 内存 SQLite 单连接用例不附加锁子句。
	if q.Dialect() == dialect.Postgres {
		q.ForUpdate()
	}
}

// clock 在控制行加锁之后读取数据库核验时刻，内存 SQLite 沿用进程时钟。
func (s *seeding) clock(ctx context.Context) (time.Time, error) {
	var rows []struct {
		Version int64     // 企业配置版本
		Stamp   time.Time // 数据库核验时刻
	}
	err := s.tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(s.in.TenantID))).Select(hcmtenantguard.FieldVersion).
		Modify(selectTime).Scan(ctx, &rows)
	// 数据库查询失败不得退回本地时钟。
	if err != nil {
		return time.Time{}, err
	}
	// 控制行缺失时无法确认时刻。
	if len(rows) != 1 {
		return time.Time{}, ErrForbidden
	}
	return clockOf(rows[0].Stamp), nil
}

// selectTime PostgreSQL 在拿到企业锁之后追加数据库时钟，SQL 形状与角色管理保持一致。
func selectTime(s *sql.Selector) {
	if s.Dialect() == dialect.Postgres {
		s.AppendSelectAs("clock_timestamp()", "stamp")
	}
}

// sharedRow PostgreSQL 对账号失效行加共享锁，换绑、停用与初始化互斥。
func sharedRow(q *sql.Selector) {
	// 内存 SQLite 单连接用例不附加锁子句。
	if q.Dialect() == dialect.Postgres {
		q.ForShare()
	}
}

// clockOf 数据库未返回时钟时沿用进程时钟。
func clockOf(stamp time.Time) time.Time {
	if stamp.IsZero() {
		return time.Now()
	}
	return stamp
}

// require 数据库错误原样返回，条件不成立时按无权处理。
func require(ok bool, err error) error {
	// 区分数据库故障与身份无效。
	if err != nil {
		return err
	}
	// 前置条件不成立时不区分具体原因。
	if !ok {
		return ErrForbidden
	}
	return nil
}

// checkAccount 企业启用、账号正常，成员属于该账号并在锁内核验时刻有效。
func (s *seeding) checkAccount(ctx context.Context) error {
	in, db, now := s.in, s.tx, s.now
	// 企业必须已启用、未到期且未删除。
	ok, err := db.Tenant.Query().Where(tenant.ID(in.TenantID), tenant.StatusEQ(tenant.StatusOn), tenant.DeletedAtIsNil(),
		tenant.Or(tenant.ExpiredAtIsNil(), tenant.ExpiredAtGT(now))).Exist(ctx)
	if err = require(ok, err); err != nil {
		return err
	}
	// 账号必须属于该企业、未锁定且状态正常。
	ok, err = db.User.Query().Where(user.ID(in.UserID), user.TenantID(in.TenantID), user.StatusEQ(user.StatusNormal),
		user.DeletedAtIsNil(), user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(now))).Exist(ctx)
	if err = require(ok, err); err != nil {
		return err
	}
	// 成员必须同时指向该企业和该账号，状态有效且在有效期内。
	ok, err = db.Membership.Query().Where(membership.ID(in.MembershipID), membership.TenantID(in.TenantID),
		membership.UserID(in.UserID), membership.DeletedAtIsNil(), membership.StatusEQ(membership.StatusActive),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now))).Exist(ctx)
	return require(ok, err)
}

// checkAdmin 指定角色须为本企业受保护、启用、PRESET 的 platform:admin。
func (s *seeding) checkAdmin(ctx context.Context) error {
	in := s.in
	// 平台角色须受保护、启用、未删除且编码为 platform:admin，禁止按角色名称放行。
	ok, err := s.tx.Role.Query().Where(role.ID(in.RoleID), role.TenantID(in.TenantID), role.Code(adminCode),
		role.IsProtectedEQ(true), role.TypeEQ(role.TypeTenant), role.StatusEQ(role.StatusOn), role.DeletedAtIsNil()).Exist(ctx)
	if err = require(ok, err); err != nil {
		return err
	}
	// 扩展须属于本企业且为启用的预设，并保留其版本供范围来源和审计使用。
	p, err := s.tx.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(in.TenantID)), hcmroleprofile.ID(int64(in.RoleID)),
		hcmroleprofile.Kind("PRESET"), hcmroleprofile.State("ENABLED"), hcmroleprofile.ArchivedAtIsNil()).Only(ctx)
	s.profile = p
	return err
}

// checkLink 成员与管理员角色的平台关系须有效且在锁内核验时刻处于有效期。
func (s *seeding) checkLink(ctx context.Context) error {
	in, now := s.in, s.now
	ok, err := s.tx.MembershipRole.Query().Where(membershiprole.TenantID(in.TenantID), membershiprole.RoleID(in.RoleID),
		membershiprole.MembershipID(in.MembershipID), membershiprole.DeletedAtIsNil(),
		membershiprole.StatusEQ(membershiprole.StatusActive),
		membershiprole.Or(membershiprole.StartAtIsNil(), membershiprole.StartAtLTE(now)),
		membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(now))).Exist(ctx)
	return require(ok, err)
}

// checkVacant 企业不得已有任何账套，首个管理账套只建立一次。
func (s *seeding) checkVacant(ctx context.Context) error {
	ok, err := s.tx.HcmBook.Query().Where(hcmbook.TenantID(int64(s.in.TenantID))).Exist(ctx)
	// 已有账套属于冲突，不能按首条记录或默认标识接管。
	if err == nil && ok {
		return ErrConflict
	}
	return err
}

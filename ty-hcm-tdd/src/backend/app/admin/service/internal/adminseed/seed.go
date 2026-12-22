// Package adminseed 负责受控首个管理员和初始账套的授权数据写入，全部写入位于调用方事务。
package adminseed

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/data/ent"
	_ "go-wind-admin/app/admin/service/internal/data/ent/runtime"
)

// 受控错误，由调用方映射为统一服务错误。
var (
	ErrInvalid   = errors.New("初始化输入或批准依据不合法")
	ErrForbidden = errors.New("指定的企业、账号或预设不是受控初始管理员")
	ErrConflict  = errors.New("企业已有账套或平台目录冲突，未接管")
)

// Input 首个管理账套的受控输入，全部由外层受控流程显式提供。
type Input struct {
	TenantID     uint32    // 企业
	UserID       uint32    // 初始管理员账号
	MembershipID uint32    // 该账号在本企业的成员
	RoleID       uint32    // 本企业受保护的 platform:admin 预设角色
	Code         string    // 账套稳定编号
	Name         string    // 账套展示名
	TimeZone     string    // 企业确认的 IANA 时区
	Evidence     string    // 明确批准依据
	From         time.Time // 授权起始时刻，含
	Until        time.Time // 授权失效时刻，不含
}

// seeding 收拢同一事务内的调用方事务、显式输入和已写入的数据，避免长参数列表。
type seeding struct {
	opener     *Opener             // 增开账套的实际操作人
	tx         *ent.Tx             // 调用方事务，本包不提交、不回滚、不另开事务
	in         Input               // 显式输入
	loc        *time.Location      // 已确认的账套时区
	now        time.Time           // 锁内核验时刻
	version    int64               // 写入前的企业配置版本
	epoch      int64               // 账号失效版本，即身份代次
	book       *ent.HcmBook        // 新建账套
	profile    *ent.HcmRoleProfile // 管理员预设扩展
	grant      *ent.HcmGrant       // 管理授权
	assignment *ent.HcmAssignment  // 初始分配
	scope      *ent.HcmMemberScope // 成员管理范围
}

// Create 在调用方事务内建立首个管理账套及其管理授权，成功返回新账套标识。
// 视图由调用方通过 ctx 提供，本函数不切换视图，不提交、不回滚，也不另开事务。
func Create(ctx context.Context, tx *ent.Tx, in Input) (int64, error) {
	// 没有调用方事务时无法保证同一事务，按输入不合法拒绝。
	if tx == nil {
		return 0, ErrInvalid
	}
	// 先检查输入格式，无效操作不占用数据库锁。
	loc, err := in.validate()
	if err != nil {
		return 0, err
	}
	s := &seeding{tx: tx, in: in, loc: loc}
	id, err := s.run(ctx)
	// 调用方负责按错误提交或回滚整个事务。
	return id, failed(err)
}

// run 按固定顺序完成核验、写入和审计，任一步失败即返回，由调用方回滚整个事务。
func (s *seeding) run(ctx context.Context) (int64, error) {
	steps := []func(context.Context) error{s.verify, s.newBook, s.authorize, s.project, s.record}
	// 顺序固定：先核验身份，账套先于授权，审计与版本最后写入。
	for _, step := range steps {
		// 不吞掉任何一步的错误。
		if err := step(ctx); err != nil {
			return 0, err
		}
	}
	return s.book.ID, nil
}

// validate 拒绝缺少标识、批准依据、显式账套码或名称、有效时区和起止时刻的输入，返回已确认的账套时区。
func (in *Input) validate() (*time.Location, error) {
	in.Code, in.Name, in.Evidence = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), strings.TrimSpace(in.Evidence)
	// 四个标识和三项文本均须显式提供，不接受纯空白。
	if in.TenantID == 0 || in.UserID == 0 || in.MembershipID == 0 || in.RoleID == 0 ||
		!validText(in.Code, 64) || !validText(in.Name, 120) || !validText(in.Evidence, 500) {
		return nil, ErrInvalid
	}
	return in.validateTime()
}

// validateTime 时区须为可加载的 IANA 名称，区间含起点不含终点且终点晚于起点。
func (in *Input) validateTime() (*time.Location, error) {
	// 本机时区随部署环境变化，不能作为经确认的企业设置。
	if in.TimeZone == "" || in.TimeZone == "Local" || in.From.IsZero() || in.Until.IsZero() || !in.Until.After(in.From) {
		return nil, ErrInvalid
	}
	// 无法加载的时区名称按输入不合法处理。
	loc, err := time.LoadLocation(in.TimeZone)
	if err != nil {
		return nil, ErrInvalid
	}
	return loc, nil
}

// validText 文本须非空、为合法 UTF-8、不含空字符且不超过限定字符数。
func validText(s string, n int) bool {
	return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= n
}

// failed 将约束冲突、对象缺失和歧义映射为受控错误，其余系统错误原样返回。
func failed(err error) error {
	// 并发初始化或目录唯一键冲突统一按冲突处理。
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	// 对象缺失不区分详情，避免泄露其他企业的数据。
	if ent.IsNotFound(err) {
		return ErrForbidden
	}
	// 数据存在歧义时不接管。
	if ent.IsNotSingular(err) {
		return ErrConflict
	}
	return err
}

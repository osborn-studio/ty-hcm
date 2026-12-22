// 读取、预览和提交共用一份核准逻辑，不能跨事务复用已解算权限。
package rolepolicy

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"go-wind-admin/pkg/entgo/viewer"
)

// Read 对无核准目录的账套不披露其配置。
func Read(ctx context.Context, tx *ent.Tx, q Query) (View, error) {
	s, err := inspect(ctx, tx, q)
	if err != nil {
		return View{}, err
	}
	return s.view, nil
}

// Check 校验整份期望模板，仅返回变更前快照，供外层预览和提交复核。
func Check(ctx context.Context, tx *ent.Tx, q Query, desired []Rule) (View, error) {
	s, err := verify(ctx, tx, q, desired)
	if err != nil {
		return View{}, err
	}
	return s.view, nil
}

// Apply 调用方须先取得企业管理锁、验证预览摘要并负责提交或回滚。
func Apply(ctx context.Context, tx *ent.Tx, q Query, desired []Rule) error {
	s, err := verify(ctx, tx, q, desired)
	if err != nil {
		return err
	}
	return s.persist()
}

// subject 用账套和事项编号定位可配置的完整业务条件。
type subject struct {
	book int64  // 账套
	id   string // 核准事项
}

// choice 由服务端目录和原授权解算出的可转授边界。
type choice struct {
	source  string            // 版本
	item    scopecatalog.Item // 受控事项
	link    scopeitem.Link    // 有效目录或待创建
	current Rule              // 原配置
}

// snapshot 生命周期仅限于一次外部事务。
type snapshot struct {
	books      []int64                // 与已核准目录一一对应的账套编号
	Query                             // 管理层授权的输入
	ctx        context.Context        // 本次操作的系统视图
	tx         *ent.Tx                // 外层同一笔事务
	db         *ent.Client            // 外层事务只读视图，亦供目录核验投影
	profile    *ent.HcmRoleProfile    // 企业角色修订
	catalogs   []scopecatalog.Catalog // 受控身份及其目录
	grants     []*ent.HcmGrant        // 本角色未截止的业务修订
	projection map[int64]bool         // 企业权限投影
	blocked    map[int64]bool         // 不可恢复的显式拒绝或已删除关系
	choices    map[subject]*choice    // 可转授事项
	order      []subject              // 账套和目录稳定顺序
	view       View                   // 脱敏后的结果
	updates    []scopelimit.Input     // 仅变更事项
	items      []scopeitem.Item       // 每项对应的平台权限
}

// inspect 所有依据在同一时刻及事务内核对。
func inspect(ctx context.Context, tx *ent.Tx, q Query) (*snapshot, error) {
	if tx == nil || q.UserID == 0 || q.RoleID == 0 || q.TenantID == 0 || q.At.IsZero() {
		return nil, roles.ErrInvalid
	}
	s := &snapshot{Query: q, ctx: viewer.NewSystemViewerContext(ctx), tx: tx, db: tx.Client(), choices: map[subject]*choice{}}
	// 角色、账套和自然人授权必须先成立。
	if err := s.role(); err != nil {
		return nil, err
	}
	if err := s.authorize(); err != nil {
		return nil, err
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, s.fingerprint()
}

// verify 归档或停用的角色不能继续发布模板。
func verify(ctx context.Context, tx *ent.Tx, q Query, desired []Rule) (*snapshot, error) {
	s, err := inspect(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	// 预览到落库期间可能更换了数据库锁之外的核准目录。
	if q.ExpectedFingerprint != "" && q.ExpectedFingerprint != s.view.Fingerprint {
		return nil, roles.ErrConflict
	}
	if s.profile.State != "DRAFT" && s.profile.State != "ENABLED" || s.profile.ArchivedAt != nil {
		return nil, roles.ErrForbidden
	}
	return s, s.selectRules(desired)
}

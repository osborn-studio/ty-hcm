// 角色目录按企业隔离，复用平台目录并批量加载生命周期。
package roles

import (
	"context"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"unicode"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// 正式编码由系统预设。自定义角色创建时单独分配不可更改的稳定编码。
var presets = []Row{
	{Code: "platform:admin", Name: "系统管理员", Description: "管理本企业账号和授权"},
	{Code: "hcm:management", Name: "管理层", Description: "按分工审核和确认业务"},
	{Code: "hcm:hr", Name: "HR 专员", Description: "按授权范围办理人事业务"},
	{Code: "hcm:employee", Name: "普通员工", Description: "员工本人自助"},
}

// nameKey 企业内判重忽略空白和英文字母大小写。
func nameKey(name string) string {
	return strings.Map(func(r rune) rune {
		// 判重忽略所有空白字符。
		if unicode.IsSpace(r) {
			return -1
		}
		// 仅折叠英文字母大小写。
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, name)
}

// EnsurePresets 仅创建四个受保护的角色，不授予账号任何权限。
func (s *Store) EnsurePresets(ctx context.Context, tenantID uint32) error {
	// 不能在无企业范围时初始化。
	if tenantID == 0 {
		return ErrInvalid
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	return s.inTx(ctx, func(tx *ent.Tx) error {
		return EnsurePresetsInTx(ctx, tx, tenantID)
	})
}

// EnsurePresetsInTx 首次引导时纳入调用方的企业和初始授权事务。
func EnsurePresetsInTx(ctx context.Context, tx *ent.Tx, tenantID uint32) error {
	// 不允许在默认企业上下文创建受保护角色。
	if tenantID == 0 {
		return ErrInvalid
	}
	_, err := guard(ctx, tx, tenantID, true)
	// 首次初始化创建授权控制行。
	if ent.IsNotFound(err) {
		_, err = tx.HcmTenantGuard.Create().SetID(int64(tenantID)).Save(ctx)
	}
	// 预设初始化须先取得企业控制行。
	if err != nil {
		return err
	}
	// 初始化遇到名称或编码异常时回滚整个事务，不能静默覆盖旧身份。
	if err := seedPresets(ctx, tx, tenantID); err != nil {
		return err
	}
	return VerifyPresets(ctx, tx, tenantID)
}

// seedPresets 批量读取并写入缺少的预设。遇到冲突时不接管来源未知的角色。
func seedPresets(ctx context.Context, tx *ent.Tx, tid uint32) error {
	var codes []string
	// 仅批量读取四个固定编码。
	for _, r := range presets {
		codes = append(codes, r.Code)
	}
	existing, err := tx.Role.Query().Where(role.TenantID(tid), role.CodeIn(codes...)).All(ctx)
	// 无法核实原编码时不新增角色。
	if err != nil {
		return err
	}
	seen, err := checkExisting(ctx, tx, existing, tid)
	// 已被非预设占用时将冲突返回初始化流程。
	if err != nil {
		return err
	}
	return seedMissing(ctx, tx, tid, seen)
}

// seedMissing 通过两次批写形成预设及扩展的一一对应。
func seedMissing(ctx context.Context, tx *ent.Tx, tid uint32, seen map[string]bool) error {
	var adds []*ent.RoleCreate
	// 先生成四个构造器，再按批写入。
	for _, r := range presets {
		// 保留已有预设。
		if !seen[r.Code] {
			adds = append(adds, newRole(tx, tid, r, true))
		}
	}
	// 重复初始化无需插入。
	if len(adds) == 0 {
		return nil
	}
	created, err := tx.Role.CreateBulk(adds...).Save(ctx)
	// 平台写入失败不生成孤立扩展。
	if err != nil {
		return err
	}
	return seedProfiles(ctx, tx, tid, created)
}

// checkExisting 不允许用创建预设的操作覆盖原平台的非预设数据。
func checkExisting(ctx context.Context, tx *ent.Tx, rows []*ent.Role, tid uint32) (map[string]bool, error) {
	seen := map[string]bool{}
	// 新企业未占用预设编码。
	if len(rows) == 0 {
		return seen, nil
	}
	mapped, err := attachProfiles(ctx, tx, tid, rows)
	// 扩展缺失时不能确认预设来源。
	if err != nil {
		return nil, err
	}
	// 逐项核对已有的平台保护标记。
	for i, r := range mapped {
		v := rows[i]
		// 预设异常时拒绝覆盖。
		if r.Kind != "PRESET" || r.State != "ENABLED" || v.IsProtected == nil || !*v.IsProtected {
			return nil, ErrConflict
		}
		seen[r.Code] = true
	}
	return seen, nil
}

// newRole 统一生成租户内平台角色。
func newRole(tx *ent.Tx, tid uint32, r Row, protected bool) *ent.RoleCreate {
	status := role.StatusOff
	// 只有预设在创建时直接启用。
	if protected {
		status = role.StatusOn
	}
	return tx.Role.Create().SetTenantID(tid).SetName(r.Name).SetCode(r.Code).
		SetDescription(r.Description).SetType(role.TypeTenant).SetIsProtected(protected).SetStatus(status)
}

// seedProfiles 预设角色直接启用，禁止创建自定义角色占用预设名称。
func seedProfiles(ctx context.Context, tx *ent.Tx, tid uint32, rows []*ent.Role) error {
	adds := make([]*ent.HcmRoleProfileCreate, 0, len(rows))
	// 逐条构建同一企业的预设扩展。
	for _, r := range rows {
		// 拒绝缺少主名称的角色。
		if r.Name == nil {
			return ErrConflict
		}
		adds = append(adds, tx.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(tid)).
			SetKind("PRESET").SetState("ENABLED").SetNameKey(nameKey(*r.Name)))
	}
	return tx.HcmRoleProfile.CreateBulk(adds...).Exec(ctx)
}

// List 按相同的授权快照分页，计数和内容使用同一条件。
func (s *Store) List(ctx context.Context, a Actor, f Filter) (rows []Row, count int, err error) {
	// 查询前检查分页与搜索条件。
	if err = f.normalize(); err != nil {
		return nil, 0, err
	}
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	err = s.inTx(ctx, func(tx *ent.Tx) error {
		// 同一事务重新核准列表访问资格。
		if _, e := verifyActor(ctx, tx, a, false); e != nil {
			return e
		}
		rows, count, err = listRows(ctx, tx, a.TenantID, f)
		return err
	})
	// 事务失败时清除可能已读取的角色数据。
	if err != nil {
		return nil, 0, err
	}
	return
}

// normalize 列表参数设默认值并限制每页最大条数。
func (f *Filter) normalize() error {
	// 默认从第一页开始。
	if f.Page == 0 {
		f.Page = 1
	}
	// 未指定页大小时使用默认值。
	if f.PageSize == 0 {
		f.PageSize = 20
	}
	f.Query = strings.TrimSpace(f.Query)
	// 限制单页规模与查询长度。
	if f.PageSize > 100 || !validText(f.Query, 120) {
		return ErrInvalid
	}
	return nil
}

// listRows 仅列出具有有效 HR 扩展的本企业角色。
func listRows(ctx context.Context, tx *ent.Tx, tid uint32, f Filter) ([]Row, int, error) {
	q := visibleRoles(tx, tid, f.Query)
	count, err := q.Clone().Count(ctx)
	// 计数失败不能误报空列表。
	if err != nil {
		return nil, 0, err
	}
	offset := uint64(f.Page-1) * uint64(f.PageSize)
	// 越界页仍返回完整计数。
	if offset >= uint64(count) {
		return []Row{}, count, nil
	}
	rows, err := q.Order(ent.Asc(role.FieldID)).Limit(int(f.PageSize)).Offset(int(offset)).All(ctx)
	// 角色页读取失败时不给出部分结果。
	if err != nil {
		return nil, 0, err
	}
	out, err := attachProfiles(ctx, tx, tid, rows)
	return out, count, err
}

// visibleRoles 排除同企业内缺少业务扩展的纯平台角色。
func visibleRoles(tx *ent.Tx, tid uint32, search string) *ent.RoleQuery {
	q := tx.Role.Query().Where(role.TenantID(tid), role.DeletedAtIsNil(), func(s *sql.Selector) {
		p := sql.Table(hcmroleprofile.Table)
		s.Where(sql.In(s.C(role.FieldID), sql.Select(hcmroleprofile.FieldID).From(p).
			Where(sql.EQ(p.C(hcmroleprofile.FieldTenantID), int64(tid)))))
	})
	// 关键词匹配名称或稳定编码。
	if search != "" {
		q.Where(role.Or(role.NameContainsFold(search), role.CodeContainsFold(search)))
	}
	return q
}

// attachProfiles 一次加载同租户的扩展行，禁止循环查询。
func attachProfiles(ctx context.Context, tx *ent.Tx, tid uint32, rows []*ent.Role) ([]Row, error) {
	ids := make([]int64, len(rows))
	// 收集当前页角色标识。
	for i, r := range rows {
		ids[i] = int64(r.ID)
	}
	profiles, err := tx.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(tid)), hcmroleprofile.IDIn(ids...)).All(ctx)
	// 扩展读取失败时不返回不完整的角色。
	if err != nil {
		return nil, err
	}
	byID := map[int64]*ent.HcmRoleProfile{}
	// 按角色标识建立扩展索引。
	for _, p := range profiles {
		byID[p.ID] = p
	}
	return combineRows(rows, byID)
}

// combineRows 按查询顺序合并扩展及平台字段。
func combineRows(rows []*ent.Role, byID map[int64]*ent.HcmRoleProfile) ([]Row, error) {
	out := make([]Row, len(rows))
	// 还原原查询的排序。
	for i, r := range rows {
		p := byID[int64(r.ID)]
		// 拒绝返回字段不完整的角色。
		if p == nil || r.Name == nil || r.Code == nil {
			return nil, ErrConflict
		}
		out[i] = Row{ID: r.ID, Name: *r.Name, Code: *r.Code, Kind: p.Kind, State: p.State, Version: p.Version}
		// 旧平台允许为空的说明按原意展示。
		if r.Description != nil {
			out[i].Description = *r.Description
		}
	}
	return out, nil
}

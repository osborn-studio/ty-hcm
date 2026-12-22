// 角色变更预览、确认及启停操作。
package roles

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/pkg/entgo/viewer"
)

// Change 同一次操作的预览和确认使用相同输入，确认还须附带配置版本。
type Change struct {
	Code            string `json:"code,omitempty"`  // 仅企业入口创建时指定的稳定编码
	ID              uint32 `json:"id"`              // 角色主键
	Name            string `json:"name"`            // 显示名称
	Description     string `json:"description"`     // 职责说明
	Action          string `json:"action"`          // 变更动作
	RequestKey      string `json:"requestKey"`      // 同次重试键
	Reason          string `json:"reason"`          // 依据
	ExpectedVersion int64  `json:"expectedVersion"` // 角色版本
	GuardVersion    int64  `json:"guardVersion"`    // 预览版本
}

// Impact 预览作用范围，不改变已生效分配。
type Impact struct {
	Row          Row   // 预期新值
	Members      int   // 影响成员
	Rules        int   // 规则引用
	Tasks        int   // 在途任务
	GuardVersion int64 // 企业配置版本
}

// operation 收拢同一事务所需的可信上下文，防止遗漏企业条件。
type operation struct {
	store     *Store    // 角色服务
	actor     Actor     // 已认证调用人
	input     Change    // 规范输入
	now       time.Time // 当前核验时刻
	principal string    // 本次绑定身份
	before    Row       // 变更前版本
	impact    Impact    // 变更后状态与影响
}

// validate 拒绝未指定版本的修改、非法幂等键及超限名称。
func (c *Change) validate() error {
	c.Name = strings.TrimSpace(c.Name)
	c.Description = strings.TrimSpace(c.Description)
	c.Reason = strings.TrimSpace(c.Reason)
	// 新增不接收既有标识，修改必须附原版本。
	if (c.Action == "CREATE") != (c.ID == 0) || c.ExpectedVersion < 0 || (c.ID == 0) != (c.ExpectedVersion == 0) {
		return ErrInvalid
	}
	return c.validateContent()
}

// validateContent 验证请求标识和各动作必填字段。
func (c *Change) validateContent() error {
	// 请求标识与操作原因须符合记录格式。
	if !validKey(c.RequestKey) || !validText(c.Reason, 500) {
		return ErrInvalid
	}
	// 各动作只校验其业务必填项。
	switch c.Action {
	case "CREATE", "EDIT":
		// 职责说明和角色名均须可显示。
		if c.Name == "" || !validText(c.Name, 64) || c.Description == "" || !validText(c.Description, 500) {
			return ErrInvalid
		}
	case "DISABLE", "ARCHIVE", "DELETE":
		// 停用、归档及删除须给出处理依据。
		if c.Reason == "" {
			return ErrInvalid
		}
	case "ENABLE":
	default:
		return ErrInvalid
	}
	return nil
}

// validText 输入须为 PostgreSQL 可存储的合法字符。
func validText(s string, n int) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= n
}

// validKey 请求标识须为非空可见 ASCII。
func validKey(key string) bool {
	// 限制写请求标识长度。
	if len(key) == 0 || len(key) > 128 {
		return false
	}
	// 仅接受可见字符。
	for _, r := range key {
		// 排除空格和控制字符。
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

// Preview 仅保留短期预览摘要，使用共享锁读取变更依据。
func (s *Store) Preview(ctx context.Context, a Actor, c Change) (Impact, error) {
	op := &operation{store: s, actor: a, input: c}
	// 预览失败时丢弃中间结果。
	if err := op.run(ctx, false); err != nil {
		return Impact{}, err
	}
	return op.impact, nil
}

// Change 在控制行锁内先查已受理结果，再确认当前输入对应的预览。
func (s *Store) Change(ctx context.Context, a Actor, c Change) (Row, error) {
	op := &operation{store: s, actor: a, input: c}
	// 事务未完成前不返回受理版本。
	if err := op.run(ctx, true); err != nil {
		return Row{}, err
	}
	return op.impact.Row, nil
}

// run 仅接纳服务端确认的管理成员，并重新核验账号、成员和管理关系。
func (op *operation) run(ctx context.Context, write bool) error {
	a := op.actor
	// 仅接纳具有完整管理身份的调用。
	if !a.Admin || a.TenantID == 0 || a.UserID == 0 || a.MembershipID == 0 {
		return ErrForbidden
	}
	// 先检查请求格式，避免无效操作占用数据库锁。
	if err := op.input.validate(); err != nil {
		return err
	}
	// 旧版仍按系统自动发码，企业入口由管理员选定编码。
	if err := op.actor.validateEntry(op.input); err != nil {
		return err
	}
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	return op.store.inTx(ctx, func(tx *ent.Tx) error { return op.authorize(ctx, tx, write) })
}

// authorize 在同一事务锁内核准身份及授权快照。
func (op *operation) authorize(ctx context.Context, tx *ent.Tx, write bool) error {
	a := op.actor
	basis, err := verifyActor(ctx, tx, a, write)
	// 授权快照无法取得时拒绝后续变更。
	if err != nil {
		return err
	}
	op.principal = fmt.Sprintf("%d/%d/%d", a.UserID, a.MembershipID, basis.epoch)
	op.impact.GuardVersion = basis.version
	op.now = basis.now
	return op.decide(ctx, tx, write)
}

// decide 已受理命令按当前权限回读；新请求须重新核验业务输入及依赖。
func (op *operation) decide(ctx context.Context, tx *ent.Tx, write bool) error {
	// 仅确认请求需要检查既有受理结果。
	if write {
		done, err := op.replay(ctx, tx)
		// 重试成功后直接返回原始版本。
		if err != nil || done {
			return err
		}
		// 新操作依赖预览时的企业配置。
		if op.input.GuardVersion != op.impact.GuardVersion {
			return ErrConflict
		}
	}
	return op.confirm(ctx, tx, write)
}

// confirm 使用当前配置重新计算影响，再决定是否接受写入。
func (op *operation) confirm(ctx context.Context, tx *ent.Tx, write bool) error {
	// 按锁内的最新角色和引用重算影响。
	if err := op.prepare(ctx, tx); err != nil {
		return err
	}
	// 对比待确认的完整参数和影响摘要。
	if err := op.previewed(write); err != nil {
		return err
	}
	// 预览不进入写入阶段。
	if !write {
		return nil
	}
	return op.submit(ctx, tx)
}

// submit 一次提交平台角色、业务版本和审计记录。
func (op *operation) submit(ctx context.Context, tx *ent.Tx) error {
	// 先更新角色及受影响记录。
	if err := op.persist(ctx, tx); err != nil {
		return err
	}
	// 审计不可用时回滚本次变更。
	if err := op.record(ctx, tx); err != nil {
		return err
	}
	return tx.HcmTenantGuard.UpdateOneID(int64(op.actor.TenantID)).AddVersion(1).Exec(ctx)
}

// prepare 校验角色变更，所有查询都按企业过滤。
func (op *operation) prepare(ctx context.Context, tx *ent.Tx) error {
	c := op.input
	// 仅修改既有角色时加载旧版本。
	if c.ID > 0 {
		// 拒绝来自其他企业的对象。
		if err := op.load(ctx, tx); err != nil {
			return err
		}
	}
	// 根据动作推算可发布的新状态。
	if err := op.transition(); err != nil {
		return err
	}
	// 即使只是草稿也要保留名称。
	if err := op.checkName(ctx, tx); err != nil {
		return err
	}
	// 新建角色还没有关联引用。
	if c.ID == 0 {
		return op.checkCode(ctx, tx)
	}
	return op.references(ctx, tx)
}

// checkName 同一企业内预设、归档和草稿都不能重名。
func (op *operation) checkName(ctx context.Context, tx *ent.Tx) error {
	tid := op.actor.TenantID
	c := op.input
	dup, err := tx.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(tid)),
		hcmroleprofile.NameKey(nameKey(op.impact.Row.Name)), hcmroleprofile.IDNEQ(int64(c.ID))).Exist(ctx)
	// 判重失败时禁止写入。
	if err != nil {
		return err
	}
	// 规范化同名时拒绝提交。
	if dup {
		return ErrConflict
	}
	return nil
}

// load 仅接纳具备同企业扩展的当前角色。
func (op *operation) load(ctx context.Context, tx *ent.Tx) error {
	tid := op.actor.TenantID
	current, err := tx.Role.Query().Where(role.TenantID(tid), role.ID(op.input.ID), role.DeletedAtIsNil()).Only(ctx)
	// 不可见的平台角色不进入编辑流程。
	if err != nil {
		return err
	}
	rows, err := attachProfiles(ctx, tx, tid, []*ent.Role{current})
	// 缺少扩展时无法确认原版本。
	if err != nil {
		return err
	}
	op.before = rows[0]
	return nil
}

// transition 禁止利用改名替换预设角色，启用后也不恢复旧成员。
func (op *operation) transition() error {
	c := op.input
	// 新角色先保留草稿，禁止直接启用。
	if c.Action == "CREATE" {
		op.impact.Row = Row{Code: c.Code, Name: c.Name, Description: c.Description, Kind: "CUSTOM", State: "DRAFT", Version: 1}
		return nil
	}
	return op.revise()
}

// revise 保留原角色标识，根据变更类型更新说明或状态。
func (op *operation) revise() error {
	c := op.input
	r := op.before
	// 确认用户未尝试修改受保护角色。
	if err := op.canRevise(); err != nil {
		return err
	}
	// 编辑不隐式改变启用状态。
	if c.Action == "EDIT" {
		r.Name, r.Description = c.Name, c.Description
	} else {
		next := states[r.State][c.Action]
		// 拒绝无效的前后状态组合。
		if next == "" {
			return ErrConflict
		}
		r.State = next
	}
	r.Version++
	op.impact.Row = r
	return nil
}

// canRevise 限制修改对象和版本。
func (op *operation) canRevise() error {
	r := op.before
	// 预设角色始终保留。
	if r.Kind != "CUSTOM" {
		return ErrForbidden
	}
	// 归档和已被其他人修改的版本均不可写入。
	if r.Version != op.input.ExpectedVersion || r.State == "ARCHIVED" {
		return ErrConflict
	}
	return nil
}

// states 只允许逐步启停，归档为终态。
var states = map[string]map[string]string{
	"DRAFT":    {"ENABLE": "ENABLED", "ARCHIVE": "ARCHIVED", "DELETE": "DELETED"},
	"ENABLED":  {"DISABLE": "DISABLED"},
	"DISABLED": {"ENABLE": "ENABLED", "ARCHIVE": "ARCHIVED"},
}

// persist 平台与扩展表同一事务落盘。
func (op *operation) persist(ctx context.Context, tx *ent.Tx) error {
	// 增删变更独立处理，不让删除回执误写入业务状态字段。
	if op.input.Action == "CREATE" {
		return op.createDraft(ctx, tx)
	}
	if op.input.Action == "DELETE" {
		return op.deleteDraft(ctx, tx)
	}
	// 修改现有角色时比较原版本。
	if err := op.update(ctx, tx); err != nil {
		return err
	}
	// 停用同时撤下当前及预约分配。
	if op.input.Action == "DISABLE" {
		return op.revoke(ctx, tx)
	}
	return nil
}

// createDraft 始终以停用状态和空权限创建，旧调用沿用平台自动发码。
func (op *operation) createDraft(ctx context.Context, tx *ent.Tx) error {
	r := &op.impact.Row
	if r.Code == "" {
		r.Code = "hcm:custom:" + rand.Text()
	}
	// 平台创建失败时不能写入孤立扩展。
	created, err := newRole(tx, op.actor.TenantID, *r, false).SetCreatedBy(op.actor.UserID).Save(ctx)
	if err != nil {
		return err
	}
	r.ID = created.ID
	return tx.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(op.actor.TenantID)).
		SetNameKey(nameKey(r.Name)).SetKind(r.Kind).SetState(r.State).Exec(ctx)
}

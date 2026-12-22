// Package adminwrite 在调用方锁定账号、企业和账套的事务内处理管理员变更。
package adminwrite

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrGap 表示本次变更导致管理空档或指定接替者无法按时接管。
var ErrGap = errors.New("管理员覆盖存在缺口或接替人未生效")

// Input 限于由服务端在当前事务中重新核准的成员和管理账套。
type Input struct {
	Action string               // 增设、撤销或指定交接
	Actor  roles.Actor          // 当前经办管理人
	Target accountdirectory.Row // 增设、撤销或接替的成员
	Now    time.Time            // 锁后核验时刻
	From   time.Time            // 生效时刻，含
	Until  time.Time            // 增设截止时刻，不含
	Reason string               // 办理依据
}

// change 固定当前管理预设和调用方事务。
type change struct {
	Input          // 已核准的办理信息
	tx     *ent.Tx // 调用方负责回滚和提交
	roleID uint32  // 本企业唯一受保护管理预设
}

// Apply 预览与确认执行同一条写入路径。任何错误均须由调用方回滚。
func Apply(ctx context.Context, tx *ent.Tx, in Input) error {
	// 非法输入不启动写入。
	if ctx == nil || tx == nil || !in.valid() {
		return roles.ErrInvalid
	}
	if !in.Actor.Admin || in.Actor.UserID == in.Target.ID {
		return roles.ErrForbidden
	}
	// 不接受来自请求的角色编号。
	r, err := tx.Role.Query().Where(role.TenantID(in.Actor.TenantID), role.Code("platform:admin"),
		role.TypeEQ(role.TypeTenant), role.StatusEQ(role.StatusOn), role.DeletedAtIsNil(), role.IsProtected(true)).OnlyID(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return roles.ErrForbidden
	}
	if err != nil {
		return err
	}
	c := change{Input: in, tx: tx, roleID: r}
	return c.run(ctx)
}

// valid 身份须完整，预定变更不能回填过去。
func (in Input) valid() bool {
	a, t := in.Actor, in.Target
	if a.TenantID == 0 || a.BookID <= 0 || a.MembershipID == 0 || a.UserID == 0 || t.ID == 0 || t.MembershipID == 0 {
		return false
	}
	// 办理时刻与依据是审计及历史分配的共同前提。
	if in.Now.IsZero() || in.From.Before(in.Now) || strings.TrimSpace(in.Reason) == "" || utf8.RuneCountInString(in.Reason) > 500 {
		return false
	}
	// 撤销和交接没有新的授权截止。
	if in.Action == "REMOVE" || in.Action == "HANDOVER" {
		return in.Until.IsZero()
	}
	return in.Action == "ADD" && t.BindingID > 0 && t.PersonKey != "" && t.Status == "NORMAL" && in.Until.After(in.From)
}

// scope 只认服务端确认的本企业和本账套。
func (c change) scope() continuity.Scope {
	return continuity.Scope{TenantID: c.Actor.TenantID, Key: strconv.FormatInt(c.Actor.BookID, 10)}
}

// run 用读端同一套规则验证变更前后的有效时段，覆盖凭据、绑定、拒绝与授权上限。
func (c change) run(ctx context.Context) error {
	before, err := adminscope.Timeline(ctx, c.tx.Client(), c.Actor.TenantID, c.Now)
	if err != nil {
		return err
	}
	// 失管时只允许走受控恢复。
	if !c.covered(before, c.Actor.UserID, c.Now, c.Now) {
		return roles.ErrForbidden
	}
	if err = c.write(ctx); err != nil {
		return err
	}
	// 即使写入成功也不得接受仅部分生效的增设。
	after, err := adminscope.Timeline(ctx, c.tx.Client(), c.Actor.TenantID, c.Now)
	if err != nil {
		return err
	}
	return c.verify(before, after)
}

// write 指定交接仅撤回经办人自己的管理权，绝不替接替人创建新权限。
func (c change) write(ctx context.Context) error {
	switch c.Action {
	case "ADD":
		return c.add(ctx)
	case "REMOVE":
		return c.remove(ctx, c.Target.MembershipID)
	default:
		return c.remove(ctx, c.Actor.MembershipID)
	}
}

// verify 变更不得损失任何已有管理时段，交接还须本人在交接时刻有效。
func (c change) verify(before, after []continuity.Window) error {
	// 指定接替不能借用第三人的有效管理窗口。
	if c.Action == "HANDOVER" {
		h := continuity.Handover{Now: c.Now, At: c.From, From: c.Actor.UserID, To: c.Target.ID}
		if !continuity.CheckHandover(c.scope(), h, before, after) {
			return ErrGap
		}
		return nil
	}
	// 增设必须实际取得完整申请区间，其余操作同样要求连续。
	if c.Action == "ADD" && !c.covered(after, c.Target.ID, c.From, c.Until) {
		return roles.ErrForbidden
	}
	if !continuity.CanChange(c.scope(), c.Now, before, after) {
		return ErrGap
	}
	return nil
}

// covered 管理时段已经按账号和账套合并，必须从指定起点连续覆盖至截止。
func (c change) covered(rows []continuity.Window, user uint32, from, until time.Time) bool {
	scope := c.scope()
	// 仅检查同一企业、账套和账号的实际覆盖。
	for _, w := range rows {
		if w.UserID == user && w.Scope == scope.Key && w.TenantID == scope.TenantID && !w.Start.After(from) &&
			w.End.After(from) && !w.End.Before(until) {
			return true
		}
	}
	return false
}

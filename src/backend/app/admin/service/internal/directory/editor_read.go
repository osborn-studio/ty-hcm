// 企业用户编辑仅对已获权的账号返回关联轨迹和当前账套分配。
package directory

import (
	"context"
	"errors"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

// UserEditor 以认证后的当前会话访问同一企业，调用者不指定租户和账套。
type UserEditor struct {
	Store  *Store       // Holo 通用目录
	Access *roles.Store // 整合账号事务控制
	Actor  roles.Actor  // 已认证的管理员
	Token  string       // 用于锁后复验
}

// Read 空白表单只读人员办理资格，不预创建账号。
func (u UserEditor) Read(ctx context.Context, id uint32) (*api.UserEditor, error) {
	var out *api.UserEditor
	op := roles.AccountOperation{TargetID: id}
	op.Run = func(ctx context.Context, tx *ent.Tx, s roles.AccountSnapshot) error {
		ctx = viewer.NewSystemViewerContext(ctx)
		if err := u.authority(ctx, tx, &command{kind: "user", op: Operation{ID: id}}, false); err != nil {
			return err
		}
		x := roles.Editor{Actor: u.Actor, Tx: tx, AccountSnapshot: s}
		// 表单在原事务和身份内组装。
		var err error
		out, err = readEditor(ctx, x, id)
		return err
	}
	err := u.Access.WithAccounts(ctx, u.Actor, op)
	return out, err
}

// readEditor 仅在目标、管理员和账套资料全部核实后交付结果。
func readEditor(ctx context.Context, x roles.Editor, id uint32) (*api.UserEditor, error) {
	out := &api.UserEditor{GuardVersion: x.Guard}
	if err := editorDetails(ctx, x, id, out); err != nil {
		return nil, err
	}
	// 保持原有授权状态读取顺序。
	admin, err := adminchange.ReadEditor(ctx, x, id)
	if err != nil {
		return nil, err
	}
	out.Administrator = admin
	// 时区查询失败不得交付部分表单。
	if err = editorContext(ctx, x, out); err != nil {
		return nil, err
	}
	return out, nil
}

// editorContext 在原授权事务内复用判定时刻，日历仅来自同企业已选账套。
func editorContext(ctx context.Context, e roles.Editor, out *api.UserEditor) error {
	a := e.Actor
	zone, err := scopeproof.BookZone(ctx, e.Tx.Client(), a.TenantID, a.BookID)
	// 不可核实时不伪造可编辑依据。
	if err != nil {
		return err
	}
	// 选择在读取中改变时丢弃已读取的表单。
	if zone == "" || a.Choice == nil || !a.Choice.Current(a.BookID) {
		return ErrForbidden
	}
	out.Context = &api.ScopeContext{BookId: strconv.FormatInt(a.BookID, 10), TimeZone: zone, EvaluatedAt: e.Now.UTC().Format(time.RFC3339Nano)}
	return nil
}

// editorRow 复核企业和可管账套后才查询身份或授权。
func editorRow(ctx context.Context, e roles.Editor, id uint32) (accounts.Row, error) {
	scope := accountdirectory.Scope{TenantID: e.Actor.TenantID, BookID: e.Actor.BookID, At: e.Now, Shared: e.Actor.RequireShared}
	row, err := accountdirectory.One(ctx, e.Tx.Client(), scope, id)
	if errors.Is(err, accountdirectory.ErrNotFound) {
		return accounts.Row{}, ErrNotFound
	}
	return row, err
}

// editorDetails 历史仅提供已发生关联的识别键与时间，不展示核准材料。
func editorDetails(ctx context.Context, e roles.Editor, id uint32, out *api.UserEditor) error {
	if id == 0 {
		return nil
	}
	row, err := editorRow(ctx, e, id)
	if err != nil {
		return err
	}
	out.Account = accounts.View(row)
	if err := editorBindings(ctx, e, id, out); err != nil {
		return err
	}
	out.EvaluatedAt = e.Now.UTC().Format(time.RFC3339Nano)
	if err := editorAssignments(ctx, e, int64(row.MembershipID), out); err != nil {
		return err
	}
	return editorPrevious(ctx, e, row, out)
}

// editorBindings 仅在目标成员已获准读取后加载人员绑定历史。
func editorBindings(ctx context.Context, e roles.Editor, id uint32, out *api.UserEditor) error {
	history, err := e.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(id)), hcmpersonbinding.BoundAtLTE(e.Now)).
		Order(ent.Desc(hcmpersonbinding.FieldBoundAt), ent.Desc(hcmpersonbinding.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range history {
		out.Bindings = append(out.Bindings, &api.EditorBinding{PersonKey: r.PersonKey, BoundAt: r.BoundAt.UTC().Format(time.RFC3339Nano), EndedAt: optionalDate(r.EndedAt)})
	}
	return nil
}

// editorAssignments 不合并其他账套的范围或期限，保留待生效及预约撤回。
func editorAssignments(ctx context.Context, e roles.Editor, mid int64, out *api.UserEditor) error {
	q := e.Tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(e.Actor.TenantID)), hcmassignment.BookID(e.Actor.BookID),
		hcmassignment.MembershipID(mid), hcmassignment.ValidUntilGT(e.Now),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(e.Now)))
	rows, err := q.Order(ent.Asc(hcmassignment.FieldRoleID), ent.Asc(hcmassignment.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.RoleID <= 0 || int64(uint32(r.RoleID)) != r.RoleID {
			return ErrConflict
		}
		out.Assignments = append(out.Assignments, editorPeriod(r))
	}
	return nil
}

// optionalDate 未设置截止时间时返回空串。
func optionalDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// editorPeriod 仅返回分配时段，不透露受理依据或经办人。
func editorPeriod(r *ent.HcmAssignment) *api.EditorAssignment {
	return &api.EditorAssignment{RoleId: uint32(r.RoleID), From: r.ValidFrom.UTC().Format(time.RFC3339Nano),
		Until: r.ValidUntil.UTC().Format(time.RFC3339Nano), RevokedAt: optionalDate(r.RevokedAt)}
}

// editorPrevious 最近五十次结束记录仅用于说明，不能成为可编辑关系或携带上一身份的历史。
func editorPrevious(ctx context.Context, e roles.Editor, account accounts.Row, out *api.UserEditor) error {
	if account.BindingID == 0 {
		return nil
	}
	q := e.Tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(e.Actor.TenantID)), hcmassignment.BookID(e.Actor.BookID),
		hcmassignment.MembershipID(int64(account.MembershipID)), hcmassignment.BindingID(account.BindingID),
		hcmassignment.Or(hcmassignment.ValidUntilLTE(e.Now), hcmassignment.RevokedAtLTE(e.Now)))
	rows, err := q.Order(ent.Desc(hcmassignment.FieldUpdatedAt), ent.Desc(hcmassignment.FieldID)).Limit(50).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.RoleID <= 0 || int64(uint32(r.RoleID)) != r.RoleID {
			return ErrConflict
		}
		out.PreviousAssignments = append(out.PreviousAssignments, editorPeriod(r))
	}
	return nil
}

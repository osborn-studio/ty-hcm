// 组合业务按资料、身份、授权、管理员顺序执行。所有写入的提交由调用方控制。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"slices"
)

// apply 只调用有变化的办理入口，未改动的角色和账套保留原关系。
func (x *editorRequest) apply(ctx context.Context, e roles.Editor, id uint32) error {
	person, err := x.identity(ctx, e, id)
	if err != nil {
		return err
	}
	if err = x.commonRoles(ctx, e, id); err != nil {
		return err
	}
	assignments, err := x.assignments(ctx, e, id)
	if err != nil {
		return err
	}
	var administrator string
	if a := x.input.Administrator; a != nil {
		x.impact.Administrator, administrator, err = adminchange.ApplyEditor(ctx, e, a)
		if err != nil {
			return err
		}
	}
	return x.freeze(person, assignments, administrator)
}

// identity 只有当前交易创建的账号可使用刚产生的首版身份。
func (x *editorRequest) identity(ctx context.Context, e roles.Editor, id uint32) (string, error) {
	in := x.input
	if in.IdentityAction == "" {
		return "", nil
	}
	created := in.Directory.Id == 0
	c := accounts.Change{ID: id, Action: in.IdentityAction, RequestKey: in.Directory.RequestKey, Reason: in.Reason, PersonKey: in.PersonKey, ExpectedVersion: in.AccountVersion}
	if created {
		row, err := e.Tx.HcmAccountEpoch.Get(ctx, int64(id))
		if err != nil {
			return "", err
		}
		c.ExpectedVersion = row.Version
	}
	v, proof, err := accounts.ApplyEditor(ctx, e, c, created)
	if err != nil {
		return "", err
	}
	x.impact.Identity = v.Result("")
	return proof, nil
}

// assignments 仅变更本账套显式提交的业务分配。
func (x *editorRequest) assignments(ctx context.Context, e roles.Editor, id uint32) (string, error) {
	if len(x.input.Allocations) == 0 {
		return "", nil
	}
	q := allocation.EditorQuery{Actor: e.Actor, At: e.Now, Guard: e.Guard, UserID: id, NewIdentity: x.input.IdentityAction != ""}
	for _, v := range x.input.Allocations {
		v.UserId = id
	}
	var proof string
	var err error
	x.impact.Allocations, proof, err = allocation.ApplyEditor(ctx, e.Tx, q, x.input.Allocations)
	return proof, err
}

// profileOperation 身份清退会终止所有旧角色，延后新增的通用分工到清退完成后办理。
func (x *editorRequest) profileOperation() *Operation {
	op := x.cmd.op
	op.KeepManaged = x.input.IdentityAction == "" && op.ID != 0
	if x.input.IdentityAction != "" && op.Has("roleIds") {
		op.Mask = slices.DeleteFunc(slices.Clone(op.Mask), func(k string) bool { return k == "roleIds" })
		op.Data = proto.Clone(op.Data).(*api.DirectoryItem)
		op.Data.RoleIds = nil
	}
	return &op
}

// commonRoles 新关联不继承旧权限，只受理经办人本次显式新增且不带分配历史的通用角色。
func (x *editorRequest) commonRoles(ctx context.Context, e roles.Editor, id uint32) error {
	op := x.cmd.op
	if x.input.IdentityAction == "" || !op.Has("roleIds") || len(op.Data.RoleIds) == 0 {
		return nil
	}
	op.ID, op.Mask = id, []string{"roleIds"}
	edit := userEdit{Operation: &op, at: e.Now}
	if err := edit.load(ctx, e.Tx); err != nil {
		return err
	}
	if err := edit.authorize(ctx, e.Tx.Client()); err != nil {
		return err
	}
	return edit.updateLinks(ctx, e.Tx)
}

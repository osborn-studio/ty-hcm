// 用户页与独立管理入口使用相同的管理资格、时段校验和审计。
package adminchange

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// editorState 管理时段与账号身份使用相同的数据库时刻。
func editorState(ctx context.Context, e roles.Editor) *state {
	v := &state{ctx: ctx, tx: e.Tx, view: &api.AdminStatus{GuardVersion: e.Guard}}
	v.Actor, v.Now = e.Actor, e.Now.UTC().Truncate(time.Microsecond)
	return v
}

// ReadEditor 读取候选人及本人管理期限，不输出其他管理人的名单。
func ReadEditor(ctx context.Context, e roles.Editor, id uint32) (*api.AdminStatus, error) {
	v := editorState(ctx, e)
	if err := v.load(id); err != nil {
		return nil, err
	}
	return v.view, nil
}

// ApplyEditor 仅受理已经存在的核准用户，身份切换和管理交接不能混为同一动作。
func ApplyEditor(ctx context.Context, e roles.Editor, in *api.AdminInput) (*api.AdminImpact, string, error) {
	if !e.Actor.RequireShared || e.Digest == "" || in == nil || !shape(in.UserId, in.Action, in.RequestKey) {
		return nil, "", roles.ErrInvalid
	}
	v := editorState(ctx, e)
	if err := v.check(in); err != nil {
		return nil, "", err
	}
	proof := fmt.Sprintf("%x", v.signature())
	next, err := v.apply()
	if err != nil {
		return nil, "", err
	}
	c := &api.AdminConfirm{Action: in.Action, UserId: in.UserId, RequestKey: in.RequestKey, Ticket: e.Digest}
	r := &api.AdminReceipt{GuardVersion: e.Guard + 1, Action: c.Action, Released: c.Action == "HANDOVER" && v.From.Equal(v.Now)}
	if err = v.record(c, in, next, r); err != nil {
		return nil, "", err
	}
	return v.impact(in, next), proof, nil
}

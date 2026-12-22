// 增设前验证意图、成员与管理授权覆盖边界。
package adminwrite_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestAddInvalid 非法意图、身份或时段不能通过预览。
func TestAddInvalid(t *testing.T) {
	f := prepare(t, memory(t))
	cases := map[string]func(*adminwrite.Input){
		"未知操作": func(in *adminwrite.Input) { in.Action = "EDIT" },
		"回填过去": func(in *adminwrite.Input) { in.From = in.Now.Add(-time.Second) },
		"时段倒置": func(in *adminwrite.Input) { in.Until = in.From },
		"未绑人员": func(in *adminwrite.Input) { in.Target.BindingID = 0 },
		"空白理由": func(in *adminwrite.Input) { in.Reason = "  " },
	}
	// 每次只调整一处，其余参数均有效。
	for name, alter := range cases {
		t.Run(name, func(t *testing.T) {
			in := f.in
			alter(&in)
			f.apply(t, in, roles.ErrInvalid)
		})
	}
}

// TestAddConflict 已有时段不能被静默覆盖或重叠增设。
func TestAddConflict(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	in := f.in
	in.From = in.Now
	f.apply(t, in, roles.ErrConflict)
	f.checkGrant(t)
}

// TestAddCeiling 时段越界或主体只能覆盖部分申请时拒绝授予。
func TestAddCeiling(t *testing.T) {
	f := prepare(t, memory(t))
	in := f.in
	in.Until = in.Until.Add(time.Second)
	f.apply(t, in, roles.ErrForbidden)
	// 即使授权仍有余额，接替成员提前失效也不能部分生效。
	f.db.Membership.UpdateOneID(in.Target.MembershipID).SetEndAt(f.in.Until.Add(-time.Second)).ExecX(f.ctx)
	f.apply(t, f.in, roles.ErrForbidden)
	if f.db.HcmAssignment.Query().CountX(f.ctx) != 1 {
		t.Fatal("越界申请留下新分配")
	}
}

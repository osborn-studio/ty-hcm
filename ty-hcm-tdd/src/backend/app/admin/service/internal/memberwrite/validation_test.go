// 成员写入口的明显非法输入和零写入验收。
package memberwrite

import (
	"math"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/roles"
)

// inputCase 描述一个非法输入变异。
type inputCase struct {
	name   string       // 用例名称
	mutate func(*Input) // 非法字段变异
}

// TestApplyRejectsInvalidInput 核对主键、时刻、依据和范围均在写入前拒绝。
func TestApplyRejectsInvalidInput(t *testing.T) {
	f := newFixture(t)
	assertInvalidInputs(t, f, invalidAssignmentCases())
	assertInvalidInputs(t, f, invalidScopeCases())
	assertNoWrites(t, f)
	_, err := Apply(f.ctx, nil, f.validInput())
	expectError(t, err, roles.ErrInvalid)
}

// invalidAssignmentCases 返回主体、平台标识、区间和依据的非法样本。
func invalidAssignmentCases() []inputCase {
	return []inputCase{
		{name: "企业为零", mutate: func(in *Input) { in.TenantID = 0 }},
		{name: "企业超出平台范围", mutate: func(in *Input) { in.TenantID = math.MaxUint32 + 1 }},
		{name: "账套为零", mutate: func(in *Input) { in.BookID = 0 }},
		{name: "角色为零", mutate: func(in *Input) { in.RoleID = 0 }},
		{name: "成员超出平台范围", mutate: func(in *Input) { in.MembershipID = math.MaxUint32 + 1 }},
		{name: "绑定为零", mutate: func(in *Input) { in.BindingID = 0 }},
		{name: "操作者为零", mutate: func(in *Input) { in.ActorID = 0 }},
		{name: "办理时刻为零", mutate: func(in *Input) { in.At = time.Time{} }},
		{name: "开始时刻为零", mutate: func(in *Input) { in.From = time.Time{} }},
		{name: "区间倒置", mutate: func(in *Input) { in.From = in.Until }},
		{name: "新建即到期", mutate: func(in *Input) { in.Until = in.At }},
		{name: "依据为空", mutate: func(in *Input) { in.Reason = " " }},
		{name: "依据超长", mutate: func(in *Input) { in.Reason = strings.Repeat("据", 501) }},
		{name: "撤销携带范围", mutate: func(in *Input) { in.Revoke = true }},
	}
}

// invalidScopeCases 返回授权关联、范围文本及业务日期的非法样本。
func invalidScopeCases() []inputCase {
	return []inputCase{
		{name: "授权为零", mutate: func(in *Input) { in.Scopes[0].GrantID = 0 }},
		{name: "范围类型为空", mutate: func(in *Input) { in.Scopes[0].Kind = "" }},
		{name: "范围类型超长", mutate: func(in *Input) { in.Scopes[0].Kind = strings.Repeat("k", 25) }},
		{name: "范围键为空", mutate: func(in *Input) { in.Scopes[0].Key = "" }},
		{name: "范围键超长", mutate: func(in *Input) { in.Scopes[0].Key = strings.Repeat("k", 65) }},
		{name: "工资组超长", mutate: func(in *Input) { in.Scopes[0].Group = strings.Repeat("g", 65) }},
		{name: "来源为空", mutate: func(in *Input) { in.Scopes[0].Source = "" }},
		{name: "来源超长", mutate: func(in *Input) { in.Scopes[0].Source = strings.Repeat("s", 65) }},
		{name: "业务首日为零", mutate: func(in *Input) { in.Scopes[0].DateFrom = time.Time{} }},
		{name: "业务末日为零", mutate: func(in *Input) { in.Scopes[0].DateTo = time.Time{} }},
		{name: "业务日期倒置", mutate: func(in *Input) { in.Scopes[0].DateFrom = in.Scopes[0].DateTo.AddDate(0, 0, 1) }},
	}
}

// assertInvalidInputs 逐项保留错误分类断言，并确保失败事务由外层回滚。
func assertInvalidInputs(t *testing.T, f *fixture, cases []inputCase) {
	t.Helper()
	// 每个变异都从完整合法输入开始，避免用例相互污染。
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := f.validInput()
			tc.mutate(&in)
			id, err := f.apply(t, in)
			expectError(t, err, roles.ErrInvalid)
			if id != 0 {
				t.Fatalf("非法输入返回分配标识：%d", id)
			}
		})
	}
}

// assertNoWrites 核对所有非法输入均未留下分配或平台投影。
func assertNoWrites(t *testing.T, f *fixture) {
	t.Helper()
	if count := f.db.HcmAssignment.Query().CountX(f.ctx); count != 0 {
		t.Fatalf("非法输入留下分配：%d", count)
	}
	if count := f.db.MembershipRole.Query().CountX(f.ctx); count != 0 {
		t.Fatalf("非法输入留下平台投影：%d", count)
	}
}

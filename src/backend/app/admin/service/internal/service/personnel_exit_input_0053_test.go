// 可选字段的默认值不改变业务摘要，原校验仍须拒绝错误类型和未知键。
package service

import (
	"reflect"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// TestPER0053ExitDefaults 区分默认值与空对象，非指定动作禁止出现该字段。
func TestPER0053ExitDefaults(t *testing.T) {
	q := &api.PersonnelApprovalAction{Action: "RESTORE_EXIT", ExitChange: &api.PersonnelExitChange{Revoke: true}}
	change := map[string]any{"revoke": true, "lastDay": ""}
	raw := map[string]any{"exitChange": change}
	if !canonicalExitChange(q, raw) || !reflect.DeepEqual(change, map[string]any{"revoke": true}) {
		t.Fatal("未接受显式空末日")
	}
	q.Action = "RESCHEDULE_EXIT"
	q.ExitChange = &api.PersonnelExitChange{LastDay: "2027-01-08"}
	// 显式 false 也不能靠字符串或空值替代。
	for _, value := range []any{false, "false", nil, true} {
		raw["exitChange"] = map[string]any{"lastDay": q.ExitChange.LastDay, "revoke": value}
		got := canonicalExitChange(q, raw) && reflect.DeepEqual(raw["exitChange"], map[string]any{"lastDay": q.ExitChange.LastDay})
		if got != (value == false) {
			t.Fatal("错误的撤销类型被采用")
		}
	}
	q.Action = "APPROVE"
	if canonicalExitChange(q, raw) {
		t.Fatal("错误动作附带了更正字段")
	}
}

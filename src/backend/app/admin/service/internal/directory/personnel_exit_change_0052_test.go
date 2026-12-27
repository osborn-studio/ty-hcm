// 离职变更字段仅限指定动作，撤销与延后互斥。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"testing"
)

// TestPER0052Shape 旧动作不能携带空对象，新动作不能混填或使用无效日期。
func TestPER0052Shape(t *testing.T) {
	day := &api.PersonnelExitChange{LastDay: "2026-12-31"}
	undo := &api.PersonnelExitChange{Revoke: true}
	for _, action := range []string{"APPROVE", "TAKEOVER", "CANCEL_EXIT", "CONFIRM_EXIT", "SUBMIT"} {
		if validExitFields(action, day) || validExitFields(action, &api.PersonnelExitChange{}) || !validExitFields(action, nil) {
			t.Fatal(action)
		}
	}
	// 更正才允许撤销，改期必须填真实日期。
	for _, action := range []string{"RESCHEDULE_EXIT", "RESTORE_EXIT"} {
		if !validExitFields(action, day) || validExitFields(action, undo) != (action == "RESTORE_EXIT") || validExitFields(action, nil) ||
			validExitFields(action, &api.PersonnelExitChange{LastDay: "2026-02-29"}) || validExitFields(action, &api.PersonnelExitChange{LastDay: day.LastDay, Revoke: true}) {
			t.Fatal(action)
		}
	}
}

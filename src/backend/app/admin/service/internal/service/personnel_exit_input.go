// 保留原始 JSON 严格校验，单独识别离职改动中明确提交的两个标量默认值。
package service

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/proto"
)

// canonicalExitChange 只有适用的动作可省略或明确传入空末日、未撤销。空对象和未知字段仍由原校验拒绝。
func canonicalExitChange(in proto.Message, raw map[string]any) bool {
	q, ok := in.(*api.PersonnelApprovalAction)
	if !ok || q.ExitChange == nil {
		return true
	}
	if q.Action != "RESCHEDULE_EXIT" && q.Action != "RESTORE_EXIT" {
		return false
	}
	v, ok := raw["exitChange"].(map[string]any)
	// 严格比较布尔和文本类型，拒绝 null、别名和类型转换。
	if !ok {
		return false
	}
	if v["lastDay"] == "" && q.ExitChange.Revoke {
		delete(v, "lastDay")
	}
	if v["revoke"] == false && q.ExitChange.LastDay != "" {
		delete(v, "revoke")
	}
	return len(v) != 0
}

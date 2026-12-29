// 离职改动沿用通用默认值处理，另外检查适用动作和必填内容。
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
	// 撤销与改期都必须保留有效变更内容。
	return ok && draftFields(v, q.ExitChange.ProtoReflect().Descriptor()) && len(v) != 0
}

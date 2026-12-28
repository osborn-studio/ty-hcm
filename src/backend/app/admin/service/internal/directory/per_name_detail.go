// 仅详情返回当前候选的名册核证项，不向页面暴露标记与内部依据键。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
)

// applyRosterDetail 双方无图时仅出示本次任务对应的旧档和工号经历。
func applyRosterDetail(out *api.NameTask, v *data.NameRosterDetail) {
	out.Roster = &api.NameRosterDetail{SubjectPhotoState: v.SubjectPhotoState, CandidatePhotoState: v.CandidatePhotoState, Source: v.Source, SourceRevision: v.SourceRevision, Comparison: v.Comparison}
	for _, j := range v.History {
		out.Roster.History = append(out.Roster.History, &api.NameEmployment{EmploymentNo: j.EmploymentNo, ValidFrom: j.ValidFrom, ValidUntil: j.ValidUntil})
	}
}

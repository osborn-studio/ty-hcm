// 人员导出由持久批次受理，生成、回查和领取分别复核当前身份。
package directory

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// ExportCreate 首次只受理原请求和行摘要，成品严格交由后台生成。
func (s SelfAccess) ExportCreate(ctx context.Context, q *api.PersonnelExportRequest) (*api.PersonnelExportReply, error) {
	if !exportRequestValid(q) {
		return nil, roles.ErrInvalid
	}
	saved := proto.Clone(q).(*api.PersonnelExportRequest)
	accept := &exportAcceptance{request: saved}
	out, err := rosterWork(ctx, s, true, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return x.receiveExport(s, accept)
	})
	// 事务未提交时只清理本次暂存清单。
	if err != nil {
		accept.discard()
		return nil, err
	}
	s.scheduleExport(saved.RequestId, out)
	return out, nil
}

// ExportProgress 仅允许原人按原请求号读取持久进度并唤起未结任务。
func (s SelfAccess) ExportProgress(ctx context.Context, q *api.PersonnelExportQuery) (*api.PersonnelExportReply, error) {
	if q.GetHistory() && q.RequestId == "" {
		return rosterWork(ctx, s, false, func(x *rosterSession) (*api.PersonnelExportReply, error) { return x.exportHistory(s) })
	}
	if q == nil || q.History || !validKey(q.RequestId) {
		return nil, roles.ErrInvalid
	}
	out, err := rosterWork(ctx, s, false, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return x.progressExport(s, q.RequestId)
	})
	if err == nil {
		s.scheduleExport(q.RequestId, out)
	}
	return out, err
}

// ExportDownload 先定位原件，再在独立事务中重验并审计实际领取。
func (s SelfAccess) ExportDownload(ctx context.Context, q *api.PersonnelExportDownloadRequest) (*api.PersonnelImportFileReply, error) {
	if !exportDownloadValid(q) {
		return nil, roles.ErrInvalid
	}
	return s.exportDownload(ctx, q)
}

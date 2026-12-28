// 入职改期正式入口复用选账、统一日志和锁内判定。
package service

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// PreviewReschedule 预览原单新日期，不创建命令、子单或预留。
func (s *Platform) PreviewReschedule(ctx context.Context, in *api.ReschedulePreviewRequest) (*api.ReschedulePreviewReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.ReschedulePreviewReply, error) {
		return w.PreviewReschedule(ctx, in, reschedulePreview)
	})
}

// reschedulePreview 只把既有 ArrivalDateResult 转为接口结果。
func reschedulePreview(work *directory.RescheduleWork, day string) *api.ReschedulePreviewReply {
	result := proposeReschedule(work, day)
	out := &api.ReschedulePreviewReply{Action: result.Action, Missing: result.Missing,
		ExtraFrom: result.Extra.From, ExtraUntil: result.Extra.Until}
	for _, hit := range result.Hits {
		out.Blocks = append(out.Blocks, fmt.Sprintf("lock:%d:%s:%s", hit.Basis.ID, hit.Overlap.From, hit.Overlap.Until))
	}
	return out
}

// SubmitReschedule 在子单写入口接入前按依赖缺失拒绝，不返回空成功。
func (s *Platform) SubmitReschedule(ctx context.Context, in *api.RescheduleSubmitRequest) (*api.RescheduleSubmitReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.RescheduleSubmitReply, error) {
		return w.SubmitReschedule(ctx, in, reschedulePreview)
	})
}

// ReadReschedule 在命令回读接入前按依赖缺失拒绝，不捏造结果。
func (s *Platform) ReadReschedule(ctx context.Context, in *api.RescheduleReadRequest) (*api.RescheduleReadReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.RescheduleReadReply, error) {
		return w.ReadReschedule(ctx, in)
	})
}

// RecheckRescheduleExpiry 有权核验的 HR 看原件后按新日期追加结论。
func (s *Platform) RecheckRescheduleExpiry(ctx context.Context, in *api.RescheduleExpiryRequest) (*api.RescheduleExpiryReply, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.RescheduleExpiryReply, error) {
		a, err := entryOriginals(w)
		if err != nil {
			return nil, err
		}
		return w.RecheckRescheduleExpiry(ctx, in, a)
	})
}

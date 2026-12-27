// 同名核对只开放本人任务池内的待办、回读和结论，不接收页面候选或摘要。
package service

import (
	"bytes"
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// ListNameTasks 被派到的 HR 只看到本人的待核任务。
func (s *Platform) ListNameTasks(ctx context.Context, in *api.NameTaskQuery) (*api.NameTaskPage, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameTaskPage, error) { return w.ListNameTasks(ctx, in) })
}

// GetNameTask 回读整组候选及当前结论。
func (s *Platform) GetNameTask(ctx context.Context, in *api.NameTaskQuery) (*api.NameTask, error) {
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameTask, error) { return w.GetNameTask(ctx, in) })
}

// ReadNameOriginal 只按本人任务和指定候选取一份原件，并留下本次核看证据。
func (s *Platform) ReadNameOriginal(ctx context.Context, in *api.NameOriginalQuery) (*api.NameOriginal, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	out, err := approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameOriginal, error) {
		q, e := w.NameReviewFor(ctx, in.GetReviewId(), in.GetCandidateId())
		if e != nil {
			return nil, e
		}
		d, e := s.PersonnelNameDisplay(ctx, q)
		if e != nil {
			return nil, e
		}
		req, e := d.Access.Request(ctx, in.GetAssetId())
		if e != nil {
			return nil, errView
		}
		var buf bytes.Buffer
		key, e := d.Download(ctx, req, func(_ context.Context, b []byte) (int, error) { return buf.Write(b) })
		if e != nil {
			return nil, errView
		}
		if e = d.Displayed(ctx, per.ViewTicket{Request: req, ReadKey: key}); e != nil {
			return nil, e
		}
		return &api.NameOriginal{Content: buf.Bytes(), ReadKey: key}, nil
	})
	return out, err
}

// DecideNameTask 当面核对结论由目录在锁内重验来源、候选和原件核看。
func (s *Platform) DecideNameTask(ctx context.Context, in *api.NameDecision) (*api.NameDecisionReply, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	return approvalCall(ctx, s, in, func(w directory.Workflow) (*api.NameDecisionReply, error) { return w.DecideNameTask(ctx, in) })
}

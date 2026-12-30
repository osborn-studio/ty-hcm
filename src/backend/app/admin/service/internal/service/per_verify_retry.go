// 本机重试只接收当前项目和代次，识别读数不会写回填写内容。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"time"
)

// retryEntryReading 获取本项当前依据后再交给已有进程内服务，避免持事务等待识别。
func (s *Platform) retryEntryReading(ctx context.Context, w directory.Workflow, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	in, err := parseItemInput(q)
	if err != nil || in.pass || in.verified || in.note != "" || in.readKey != "" || in.expired != nil || in.otherOwner || in.ownerConfirmed || len(q.Returns) > 0 {
		return nil, roles.ErrInvalid
	}
	cfg := s.RecognitionConfig()
	if !cfg.Enabled {
		return nil, roles.ErrConflict
	}
	var job per.PhotoRequest
	var result *api.EntryVerifyReceipt
	// 版本、经办及资料权限与手工核验一致。
	err = w.VerifyEntryRead(ctx, in.target.Case, func(ctx context.Context, tx *ent.Tx, x *directory.VerifyWork) error {
		run := itemApply{ctx: ctx, tx: tx, work: x, in: in}
		job, result, err = run.retryJob(cfg.version())
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.retryLocal(ctx, job, result)
}

// retryJob 不接受已核项、其他证件或过期的识别依据。
func (run itemApply) retryJob(engine string) (per.PhotoRequest, *api.EntryVerifyReceipt, error) {
	var job per.PhotoRequest
	if !run.currentHandler() {
		return job, nil, roles.ErrForbidden
	}
	if _, err := run.rights(); err != nil {
		return job, nil, err
	}
	state, err := run.work.ReadVerifyState(run.ctx)
	if err != nil {
		return job, nil, err
	}
	k := run.in.item
	field, ok := directory.VerifyPhotoField(k)
	// 核验代次与单据修订同时对齐。
	if !ok || state.Stage != "VERIFY" || state.Generations[k] != run.in.generation || conclusionOf(state, k).State != "" || !run.matchesPage() {
		return job, nil, roles.ErrConflict
	}
	return run.currentRetry(engine, field, state)
}

// currentRetry 读取当前版原件依据，不接收旧代查阅键。
func (run itemApply) currentRetry(engine string, field per.PhotoField, state directory.VerifyState) (per.PhotoRequest, *api.EntryVerifyReceipt, error) {
	d := run.work.Doc
	job, err := data.CurrentPhoto(d, field, d.EffectiveOn.Format(time.DateOnly), engine)
	if err != nil {
		return job, nil, roles.ErrConflict
	}
	return job, entryVerifyReceipt(state), nil
}

// matchesPage 阻止旧页触发新版原件识别。
func (run itemApply) matchesPage() bool {
	t, d := run.in.target, run.work.Doc
	return t.Revision == d.RevisionID && t.Epoch == d.FillEpoch && t.Version == d.Version
}

// retryLocal 仓储重新核实原件、代次及识别任务可重试状态。
func (s *Platform) retryLocal(ctx context.Context, j per.PhotoRequest, out *api.EntryVerifyReceipt) (*api.EntryVerifyReceipt, error) {
	worker, err := s.PersonnelRecognition(ctx, s.RecognitionConfig())
	if err != nil {
		return nil, err
	}
	// 页面原件服务使用内部数据库上下文，登录账号及当前核验资格仍由仓储在每个阶段加锁复查。
	ctx = viewer.NewSystemViewerContext(ctx)
	if _, err = worker.Run(ctx, j); err != nil {
		return nil, roles.ErrConflict
	}
	return out, nil
}

// reviewControls 逐项退补独立于本机识别功能，只有识别重试受开关限制。
func (s *Platform) reviewControls(w directory.Workflow, x *directory.VerifyWork, page directory.EntryReviewPage, out *api.EntryVerificationView) error {
	if err := x.ReviewControls(w, page, out); err != nil {
		return err
	}
	markReturnable(x, page.State, out)
	if !s.RecognitionConfig().Enabled || out.Stage != "VERIFY" {
		return nil
	}
	// 只有已经交件的可识别项目才允许重试。
	for _, item := range out.Items {
		if item.State == "PENDING" && item.RecognitionHint == "MANUAL" {
			if field, ok := directory.VerifyPhotoField(item.Item); ok {
				if _, ok := page.Readings[field]; ok {
					out.Actions = append(out.Actions, "RETRY_RECOGNITION")
					break
				}
			}
		}
	}
	return nil
}

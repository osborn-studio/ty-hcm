// 人工核验复用业务命令的受理域及重放检查，原照片归属保持不变。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reviewRefV2 仅新命令写入带版别的回执引用，保持原请求唯一域及业务对象不变。
const reviewRefV2 = "v2:"

// reviewRequest 引擎版本不影响人工选择。先定位受理域，锁内查得原命令后再核摘要。
func (t *recognitionTx) reviewRequest(d per.PhotoReview) flow.Request {
	a, j := t.store.Session, t.Job
	return flow.Request{TenantID: a.TenantID, BookID: j.Book, ActionCode: "PER_PHOTO_REVIEW",
		ActorKey:  fmt.Sprintf("u:%d:m:%d:b:%d", a.UserID, a.MembershipID, t.Binding),
		ObjectKey: fmt.Sprintf("revision:%d:%s:%d", j.Revision, j.Field, j.Generation), RequestKey: d.RequestKey}
}

// reviewDigest 只有已存在且引用严格符合旧约定的回执才可使用原算法，不做失败回退。
func (t *recognitionTx) reviewDigest(d per.PhotoReview, old *ent.HcmCommand) (string, error) {
	j := t.Job
	raw, err := json.Marshal([]any{j.Revision, j.Generation, j.PhotoVersion, t.Binding, t.Actor, t.Principal,
		d.RequestKey, d.Checked, d.Choice, d.Owner, d.Finding, strings.TrimSpace(d.Reason)})
	if err != nil {
		return "", errSecret
	}
	defer clear(raw)
	if old != nil && old.ResultRef == old.ObjectKey {
		return sumText(raw), nil
	}
	// 未知版本拒绝回读，新命令和新版回读一律要求已核准的说明凭据。
	if old != nil && old.ResultRef != reviewRefV2+old.ObjectKey {
		return "", errSecret
	}
	k := t.store.Keys
	k.mu.RLock()
	defer k.mu.RUnlock()
	return envelope.PhotoReviewDigest(k.versions["REASON"][k.active["REASON"]], raw)
}

// decideReview 按企业、账套、经办身份、动作和请求号查原命令，字段和代次不用于缩小查询。
func (t *recognitionTx) decideReview(ctx context.Context, d per.PhotoReview) (*ent.HcmPerReview, error) {
	q := t.reviewRequest(d)
	old, err := t.HcmCommand.Query().Where(c.TenantID(t.Job.Tenant), c.BookID(q.BookID), c.ActorKey(q.ActorKey),
		c.ActionCode(q.ActionCode), c.RequestKey(q.RequestKey)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, errSecret
	}
	// 同一规范化输入按命令版别计算摘要，再复用原重放校验。
	q.Digest, err = t.reviewDigest(d, old)
	if err != nil {
		return nil, errSecret
	}
	var command perstore.Command
	if err = command.Prior(q, old); err != nil {
		return nil, err
	}
	if old != nil {
		return t.reviewReceipt(ctx, old, d)
	}
	return t.acceptReview(ctx, q, d)
}

// reviewReceipt 只交付原命令的实际核验结论，不能由请求回填缺失或已失效的结果。
func (t *recognitionTx) reviewReceipt(ctx context.Context, cmd *ent.HcmCommand, d per.PhotoReview) (*ent.HcmPerReview, error) {
	j := t.Job
	row, err := t.HcmPerReview.Query().Where(v.TenantID(j.Tenant), v.BookID(j.Book), v.CommandID(cmd.ID),
		v.RevisionID(j.Revision), v.Kind("FIELD"), v.ObjectKey(string(j.Field)), v.Generation(j.Generation),
		v.MemberID(t.RecognitionTarget.Member), v.BindingID(t.Binding), v.ActorKey(t.Actor), v.BasisDigest(j.Basis),
		v.SourceKey(fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition))).Only(ctx)
	if err != nil || cmd.Outcome != "COMPLETED" || row.State != d.Choice || row.Verdict == nil {
		return nil, errSecret
	}
	if d.Validate(per.PhotoHint{Field: j.Field, Result: per.PhotoResult(*row.Verdict)}) != nil {
		return nil, errSecret
	}
	return row, nil
}

// acceptReview 当前核验代次只能新办一次。命令、密封说明、结论和审计同事务提交。
func (t *recognitionTx) acceptReview(ctx context.Context, q flow.Request, d per.PhotoReview) (*ent.HcmPerReview, error) {
	if !t.pending(ctx) {
		return nil, errSecret
	}
	h, err := t.currentHint(ctx)
	if err != nil || d.Validate(h) != nil {
		return nil, errSecret
	}
	cmd, err := t.createReviewCommand(ctx, q)
	if err != nil {
		return nil, errSecret
	}
	// 事件或变更写入失败时整笔撤销。
	row, err := t.recordReview(ctx, d, h, cmd)
	if err != nil || t.logReview(ctx, cmd, row) != nil {
		return nil, errSecret
	}
	return row, nil
}

// createReviewCommand 修订、字段和代次唯一确定核验回执，不在引用中保存决定或说明。
func (t *recognitionTx) createReviewCommand(ctx context.Context, q flow.Request) (*ent.HcmCommand, error) {
	trace := perlog.Trace(ctx)
	if trace == "" {
		trace = rand.Text()
	}
	return t.HcmCommand.Create().SetTenantID(t.Job.Tenant).SetBookID(q.BookID).SetActorKey(q.ActorKey).
		SetActionCode(q.ActionCode).SetObjectKey(q.ObjectKey).SetRequestKey(q.RequestKey).SetRequestDigest(q.Digest).
		SetTraceID(trace).SetOutcome("COMPLETED").SetResultRef(reviewRefV2 + q.ObjectKey).Save(ctx)
}

// logReview 仅记录来源命令和核验引用，不复制识别原文或人工说明。
func (t *recognitionTx) logReview(ctx context.Context, cmd *ent.HcmCommand, row *ent.HcmPerReview) error {
	details, err := json.Marshal(map[string]int64{"review": row.ID, "sourceCommand": t.Use.Command})
	if err != nil {
		return errSecret
	}
	e, err := t.HcmEvent.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetCommandID(cmd.ID).
		SetTraceID(cmd.TraceID).SetEventCode(cmd.ActionCode).SetActorKey(cmd.ActorKey).SetObjectKey(cmd.ObjectKey).
		SetOutcome(cmd.Outcome).SetDetails(details).Save(ctx)
	if err != nil {
		return errSecret
	}
	return t.HcmPerChange.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetRevisionID(row.RevisionID).
		SetCommandID(cmd.ID).SetEventID(e.ID).SetObjectKind("REVIEW").SetObjectID(row.ID).SetObjectVersion(row.Version).
		SetAfterRef(cmd.ResultRef).Exec(ctx)
}

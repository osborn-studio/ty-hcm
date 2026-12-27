// 人工核验逐项读取当前比对结果，结论、说明和办理依据同时提交。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// Review 不等待识别进程，人工先办完则不再接收旧领取结果。
func (r RecognitionRepo) Review(ctx context.Context, j per.PhotoRequest, d per.PhotoReview) (per.PhotoConclusion, error) {
	t, err := r.open(ctx, j, "REVIEW")
	if err != nil {
		return per.PhotoConclusion{}, errSecret
	}
	defer cleanup.Finish(t.Rollback)
	use, err := t.currentUse(ctx)
	if err != nil {
		return per.PhotoConclusion{}, errSecret
	}
	// 已核项同样要在本次授权和用途有效期内回读。
	row, err := t.decideReview(ctx, d)
	if err != nil {
		return per.PhotoConclusion{}, err
	}
	if !usable(use) || t.Commit() != nil {
		return per.PhotoConclusion{}, errSecret
	}
	return per.PhotoConclusion{PhotoVersion: j.PhotoVersion, Choice: row.State}, nil
}

// currentHint 停用或引擎换版时也不得跳过同一照片和字段的已知异常。
func (t *recognitionTx) currentHint(ctx context.Context) (per.PhotoHint, error) {
	j := t.Job
	h := per.PhotoHint{Field: j.Field, Source: t.Target.Source(), Result: per.NoReading}
	row, err := t.reading().Only(ctx)
	if ent.IsNotFound(err) {
		return h, nil
	}
	if err != nil || row.Verdict == nil || row.ResultSecretID == nil {
		return per.PhotoHint{}, errSecret
	}
	h.Result = per.PhotoResult(*row.Verdict)
	return h, nil
}

// recordReview 当前经办人可自核代录项，不借用独立核对人或审批凭据。
func (t *recognitionTx) recordReview(ctx context.Context, d per.PhotoReview, h per.PhotoHint, cmd *ent.HcmCommand) (*ent.HcmPerReview, error) {
	use := t.Use
	use.Command = cmd.ID
	reason, err := t.sealReason(ctx, d, use)
	if err != nil {
		return nil, errSecret
	}
	j := t.Job
	// 保存版本和结论，说明只写密文引用。
	row := t.HcmPerReview.Create().SetTenantID(j.Tenant).SetBookID(j.Book).SetRevisionID(j.Revision).
		SetMemberID(t.RecognitionTarget.Member).SetBindingID(t.Binding).SetActorKey(t.Actor).SetCommandID(cmd.ID).
		SetKind("FIELD").SetObjectKey(string(j.Field)).SetGeneration(j.Generation).SetBasisDigest(j.Basis).
		SetSourceKey(fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition)).SetPhotoState(reviewMode(h)).SetVerdict(string(h.Result)).
		SetState(d.Choice).SetNillableReasonRef(reason).SetDecidedAt(time.Now().UTC())
	if t.Principal != "" {
		row.SetPrincipalKey(t.Principal)
	}
	return row.Save(ctx)
}

// reviewMode 识别器关闭、尚未返回和非居民证件均注明人工。
func reviewMode(h per.PhotoHint) string {
	if h.Result == per.NoReading {
		return "MANUAL"
	}
	return "READ"
}

// sealReason 说明随所属项授权，不进入无资料权的审批摘要。
func (t *recognitionTx) sealReason(ctx context.Context, d per.PhotoReview, use SecretUse) (*int64, error) {
	if d.Reason == "" && d.Owner == "" && d.Finding == "" {
		return nil, nil
	}
	raw, err := json.Marshal(struct {
		Reason  string          // 已按字符计数核准的说明
		Owner   string          // 本人核实方式
		Finding per.PhotoResult // 人工发现的额外情况
	}{strings.TrimSpace(d.Reason), d.Owner, d.Finding})
	if err != nil {
		return nil, errSecret
	}
	defer clear(raw)
	ref, err := t.store.Write(ctx, t.Tx, SecretWrite{Use: use, Item: "REASON", Plain: raw})
	if err != nil {
		return nil, errSecret
	}
	return &ref.ID, nil
}

// 取图和回写分别检查权限、版本、领取期和原件留存状态。
package data

import (
	"context"
	"encoding/json"
	"strconv"

	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// Photo 仅给本机识别入口返回照片，按 0019 先提交逐件查看记录。
func (r RecognitionRepo) Photo(ctx context.Context, l per.PhotoLease) ([]byte, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return nil, errSecret
	}
	b, err := r.photo(ctx, l)
	// 采集器不可用时不返回正文。
	if err != nil {
		_ = perlog.Record(ctx, "REFUSED", errSecret)
		return nil, errSecret
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		clear(b)
		return nil, errSecret
	}
	return b, nil
}

// photo 禁止人工项、失效领取、撤权和超时返图。
func (r RecognitionRepo) photo(ctx context.Context, l per.PhotoLease) ([]byte, error) {
	if l.Manual || l.Job.Engine == "MANUAL" || r.Store.Authorize == nil {
		return nil, errSecret
	}
	// 取图前再核一次，领取后用途密钥被撤走时已领取的租约也不解密。
	if r.materials(l.Job) != nil {
		return nil, errSecret
	}
	t, err := r.open(ctx, l.Job, "PHOTO")
	if err != nil {
		return nil, errSecret
	}
	defer cleanup.Finish(t.Rollback)
	// 本机取图和完成回写分别校验领取期限。
	row, err := t.active(ctx, l)
	if err != nil {
		return nil, errSecret
	}
	return t.readPhoto(ctx, l, *row.LeaseUntil)
}

// request 读取动作固定，业务限定不可由调用端传入。
func (t *recognitionTx) request() SecretRead {
	return SecretRead{Ref: t.Asset.Ref, Book: t.Job.Book, Scope: t.Use.Scope, User: t.RecognitionTarget.User, Binding: t.Binding, Purpose: "RECOGNITION"}
}

// readPhoto 复用密文查阅边界，不生成审批核看凭证。
func (t *recognitionTx) readPhoto(ctx context.Context, l per.PhotoLease, until time.Time) ([]byte, error) {
	q := t.request()
	scope, err := t.store.Authorize(ctx, t.Tx, q)
	if err != nil || !digestCode.MatchString(scope) {
		return nil, errSecret
	}
	row, err := q.Ref.lock(ctx, t.Tx)
	if err != nil {
		return nil, errSecret
	}
	b, err := t.store.deliver(ctx, t.Tx, delivery{request: q, row: row, scope: scope, lease: &l})
	// 提交查看记录期间租约也可能失效。
	if err != nil || !time.Now().UTC().Before(until) {
		clear(b)
		return nil, errSecret
	}
	return b, nil
}

// readingPrefix 仅用于索引查阅记录，实际查阅键另加随机数，最长不超过 64 字符。
func readingPrefix(l per.PhotoLease) string {
	return "r/" + strconv.FormatInt(l.ID, 36) + "/" + strconv.FormatInt(l.Version, 36) + "/"
}

// viewed 采纳读数需本次领取的取图记录，不能用其他账号、绑定或旧版的记录。
func (t *recognitionTx) viewed(ctx context.Context, l per.PhotoLease) bool {
	j := t.Job
	ok, err := t.HcmPerViewLog.Query().Where(v.TenantID(j.Tenant), v.BookID(j.Book), v.UserID(t.RecognitionTarget.User),
		v.BindingID(t.Binding), v.SecretID(t.Asset.Ref.ID), v.AssetID(j.Asset), v.RevisionID(j.Revision),
		v.FieldCode(string(j.Field)), v.Purpose("RECOGNITION"), v.Phase("GRANTED"), v.ReadKeyHasPrefix(readingPrefix(l))).Exist(ctx)
	return err == nil && ok
}

// Finish 只用锁内现值比对，过期、撤权、过版和已核实的结果全部丢弃。
func (r RecognitionRepo) Finish(ctx context.Context, l per.PhotoLease, o per.Observation) (per.PhotoHint, error) {
	// 取图后用途密钥变化时，必须在比对原值和回写之前停止。
	if r.materials(l.Job) != nil {
		return per.PhotoHint{}, errSecret
	}
	t, err := r.open(ctx, l.Job, "FINISH")
	if err != nil {
		return per.PhotoHint{}, errSecret
	}
	defer cleanup.Finish(t.Rollback)
	row, err := t.active(ctx, l)
	if err != nil {
		return per.PhotoHint{}, errSecret
	}
	return t.finish(ctx, l, o, row)
}

// finish 实测读数必须与本次领取的取图记录匹配。
func (t *recognitionTx) finish(ctx context.Context, l per.PhotoLease, o per.Observation, row *ent.HcmPerRecognition) (per.PhotoHint, error) {
	use, err := t.finishUse(ctx, o)
	if err != nil {
		return per.PhotoHint{}, errSecret
	}
	h, err := t.Target.Compare(o)
	// 只有实测读数写入密文；人工项只登记原因类别。
	if err != nil || (h.Result != per.NoReading && !t.viewed(ctx, l)) || t.saveResult(ctx, row, o, h.Result) != nil || !time.Now().UTC().Before(*row.LeaseUntil) ||
		!usable(use) || t.Commit() != nil {
		return per.PhotoHint{}, errSecret
	}
	return h, nil
}

// finishUse 无读数时无需打开比对原文；已有输入须同一事务核对两份当前资料。
func (t *recognitionTx) finishUse(ctx context.Context, o per.Observation) (*ent.HcmPerRetention, error) {
	if !o.Unavailable && t.Target.Automatic() && t.Input.Value.ID > 0 {
		return t.comparisonUse(ctx)
	}
	return t.currentUse(ctx)
}

// currentUse 原件变更、清除或期限到达均立即阻断结果采纳。
func (t *recognitionTx) currentUse(ctx context.Context) (*ent.HcmPerRetention, error) {
	q := t.request()
	if ref, err := q.Ref.Freeze().Resolve(ctx, t.Tx); err != nil || ref != q.Ref {
		return nil, errSecret
	}
	return t.store.Uses.current(ctx, t.Tx, q)
}

// saveResult 独立用途密封读数，与当前领取任务的结论同时提交。
func (t *recognitionTx) saveResult(ctx context.Context, row *ent.HcmPerRecognition, o per.Observation, h per.PhotoResult) error {
	update := t.HcmPerRecognition.UpdateOne(row).Where(m.Version(row.Version), m.State("PROCESSING")).
		SetVerdict(string(h)).ClearLeaseUntil().AddVersion(1)
	if h == per.NoReading {
		return update.SetState("MANUAL").Exec(ctx)
	}
	ref, err := t.sealReading(ctx, o)
	if err != nil {
		return errSecret
	}
	return update.SetState("DONE").SetResultSecretID(ref.ID).Exec(ctx)
}

// sealReading 每次使用独立的密封上下文。
func (t *recognitionTx) sealReading(ctx context.Context, o per.Observation) (SecretRef, error) {
	// 不保存原图的第二份副本，也不允许以任意大段数据代替逐项读数。
	if t.Job.Engine == "MANUAL" {
		return SecretRef{}, errSecret
	}
	o = o.Bounded()
	raw, err := json.Marshal(struct {
		Value    string // 识别器返回的单项
		Obscured bool   // 缺角或反光
		NoName   bool   // 未印姓名
	}{o.Text, o.Obscured, o.NoName})
	if err != nil {
		return SecretRef{}, errSecret
	}
	defer clear(raw)
	return t.store.Write(ctx, t.Tx, SecretWrite{Use: t.Use, Item: "READING", Plain: raw})
}

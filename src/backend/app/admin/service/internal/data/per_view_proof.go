// 逐件核验使用本次查看凭据，不另立证据表或字段授权。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// Proof 由核验命令在自身事务内回查同一次查看，返回已展示记录编号。
// 授权、原件版本和记录阶段均在调用方已锁的事务内重建，旧凭据不能跨件或跨版使用。
func (r ViewRepo) Proof(ctx context.Context, tx *ent.Tx, q per.ViewRequest, key string) (int64, error) {
	if tx == nil || q.Route.Purpose != "VERIFY" || key == "" {
		return 0, errSecret
	}
	f, err := r.current(ctx, tx, q)
	if err != nil {
		return 0, ErrViewProof
	}
	_, p, err := f.find(q)
	if err != nil {
		return 0, ErrViewProof
	}
	// history 复核三段顺序、摘要和唯一性，跨件混用的键在此拒绝。
	seen, err := f.history(ctx, key)
	if err != nil || len(seen) != 1 || seen[viewTrace{p.file.ID, key}] != "VIEWED" {
		return 0, ErrViewProof
	}
	row, err := baseViews(tx, q.Route).Where(v.ReadKey(key), v.AssetID(p.file.ID), v.Phase("VIEWED")).Only(ctx)
	if err != nil || row.ID <= 0 || row.SetDigest == nil {
		return 0, ErrViewProof
	}
	return row.ID, nil
}

// EntryViewProofQuery 供核验与改期重核在同一事务内回查本次 VERIFY 查看凭据。
type EntryViewProofQuery struct {
	Docket  *ent.HcmPerDocket // 已锁当前原单
	User    int64             // 当前登录账号
	Binding int64             // 当前绑定
	Asset   int64             // 当前原件
	Edition int64             // 当前原件版本
	Key     string            // 本次查阅键
}

// ReadEntryViewProof 按企业、账套、原单、修订、经办代次、用户、绑定、原件及版本、用途 VERIFY、阶段 VIEWED 回查，返回展示记录编号。
func ReadEntryViewProof(ctx context.Context, tx *ent.Tx, q EntryViewProofQuery) (int64, error) {
	// 先按当前办理稿和状态确认本次可回查的原件版本。
	d, file, ok := q.viewTarget(ctx, tx)
	if !ok {
		return 0, ErrViewProof
	}
	// 再按当前用户、绑定和本次语义回查唯一展示记录。
	row, err := q.viewRow(ctx, tx, d, file)
	if err != nil || row.ID <= 0 || row.SecretID != file.Secret {
		return 0, ErrViewProof
	}
	// 原件行还须未被替换且版本未变。
	if !q.viewAsset(ctx, tx, d, file) {
		return 0, ErrViewProof
	}
	return row.ID, nil
}

// viewTarget 校验原单与台阶段，并按当前表单重建唯一原件。
func (q EntryViewProofQuery) viewTarget(ctx context.Context, tx *ent.Tx) (*ent.HcmPerDocket, per.Original, bool) {
	d := q.Docket
	if ctx == nil || tx == nil || !q.valid(d) {
		return nil, per.Original{}, false
	}
	set, err := VerifyOriginal(d, q.Asset, q.Edition)
	if err != nil || len(set.Files) != 1 {
		return nil, per.Original{}, false
	}
	file := set.Files[0]
	// 待到岗阶段只为改期复核证件有效期开放证件页。
	if ArrivalRecheckStage(d.Stage) && !per.IdentityCategory(file.Category) {
		return nil, per.Original{}, false
	}
	return d, file, true
}

// valid 企业、账套、原单、修订、身份和阶段必须同时明确。
func (q EntryViewProofQuery) valid(d *ent.HcmPerDocket) bool {
	if d == nil || d.Kind != "ENTRY" || d.CaseID <= 0 || d.RevisionID <= 0 || d.OwnerEpoch <= 0 || d.TenantID <= 0 || d.BookID <= 0 {
		return false
	}
	if q.User <= 0 || q.Binding <= 0 || q.Asset <= 0 || q.Edition <= 0 || q.Key == "" {
		return false
	}
	return d.Stage == "VERIFY" || ArrivalRecheckStage(d.Stage)
}

// viewRow 按企业、账套、原单、修订、用户、绑定、资产及用途回查展示记录。
func (q EntryViewProofQuery) viewRow(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, file per.Original) (*ent.HcmPerViewLog, error) {
	return tx.HcmPerViewLog.Query().Where(v.TenantID(d.TenantID), v.BookID(d.BookID), v.UserID(q.User), v.BindingID(q.Binding),
		v.Purpose("VERIFY"), v.Phase("VIEWED"), v.CaseID(d.CaseID), v.RevisionID(d.RevisionID), v.OwnerEpoch(d.OwnerEpoch),
		v.AssetID(q.Asset), v.ReadKey(q.Key), v.FieldCode(file.Category), v.SetDigestNotNil()).Only(ctx)
}

// viewAsset 原单当前表单已按件版核对，原件行还须未被替换且版本未变。
func (q EntryViewProofQuery) viewAsset(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, file per.Original) bool {
	ok, err := tx.HcmPerAsset.Query().Where(a.TenantID(d.TenantID), a.ID(q.Asset), a.Edition(q.Edition),
		a.SecretID(file.Secret), a.SupersededAtIsNil()).Exist(ctx)
	return err == nil && ok
}

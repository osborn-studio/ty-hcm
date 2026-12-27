// 核验凭据按本版字段集合批查，查看、展示和人工电话说明不得互相替代。
package directory

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	asset "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ViewProofRequest 一项当前代次和本次实际查看的查阅键。
type ViewProofRequest struct {
	Generation int32  // 当前字段代次
	ReadKey    string // 本次完整展示的查阅键
}

// ViewProofs 同一事务回查所有凭据，返回各项真实的查看或电话证据编号。
func (x *VerifyWork) ViewProofs(ctx context.Context, tx *ent.Tx, form data.EntryForm, items map[string]ViewProofRequest) (map[string]int64, error) {
	if tx == nil || len(items) == 0 {
		return nil, roles.ErrInvalid
	}
	assets, keys, err := x.proofAssets(ctx, tx, form, items)
	if err != nil {
		return nil, err
	}
	rows, err := x.viewLogs(ctx, tx, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(items))
	for item, in := range items {
		if item == "phone" {
			continue
		}
		asset := assets[item]
		proof, ok := matchViewProof(rows, in.ReadKey, asset, x.Doc.OwnerEpoch)
		if !ok {
			return nil, roles.ErrConflict
		}
		out[item] = proof
	}
	if _, ok := items["phone"]; ok {
		proof, err := x.phoneProof(ctx, tx, form)
		if err != nil {
			return nil, err
		}
		out["phone"] = proof
	}
	return out, nil
}

// proofAssets 先核当前代次并定位每项真实原件，任何未知项都整批拒绝。
func (x *VerifyWork) proofAssets(ctx context.Context, tx *ent.Tx, form data.EntryForm, items map[string]ViewProofRequest) (map[string]per.Original, []string, error) {
	out := map[string]per.Original{}
	var keys []string
	materials, err := x.materialAssets(ctx, tx, form, items)
	if err != nil {
		return nil, nil, err
	}
	for item, in := range items {
		if entryGeneration(form, item) != in.Generation {
			return nil, nil, roles.ErrConflict
		}
		if item == "phone" {
			continue
		}
		in := proofAssetInput{form: form, item: item, materials: materials}
		asset, err := x.proofAsset(in)
		if err != nil || items[item].ReadKey == "" {
			return nil, nil, roles.ErrConflict
		}
		out[item], keys = asset, append(keys, items[item].ReadKey)
	}
	return out, keys, nil
}

// proofAssetInput 一项资产及其本批材料行。
type proofAssetInput struct {
	form      data.EntryForm
	item      string
	materials map[int64]*ent.HcmPerAsset
}

// materialAssets 本批需要的登记表和材料资产只查一次。
func (x *VerifyWork) materialAssets(ctx context.Context, tx *ent.Tx, form data.EntryForm, items map[string]ViewProofRequest) (map[int64]*ent.HcmPerAsset, error) {
	var ids []int64
	for item := range items {
		if item == "registration" || item == "materials" {
			ids = append(ids, form.Content.Fields[item].Ref)
		}
	}
	rows := map[int64]*ent.HcmPerAsset{}
	if len(ids) == 0 {
		return rows, nil
	}
	found, err := tx.HcmPerAsset.Query().Where(asset.TenantID(x.Doc.TenantID), asset.IDIn(ids...), asset.SupersededAtIsNil()).ForUpdate().All(ctx)
	if err != nil || len(found) != len(ids) {
		return nil, roles.ErrConflict
	}
	for _, row := range found {
		rows[row.ID] = row
	}
	return rows, nil
}

// proofAsset 七项从照片依据取件，登记表和材料按当前字段资产版取件。
func (x *VerifyWork) proofAsset(in proofAssetInput) (per.Original, error) {
	if field, ok := verifyPhotoField(in.item); ok {
		return x.photoAsset(in.form, field)
	}
	value := in.form.Content.Fields[in.item]
	if in.item != "registration" && in.item != "materials" || value.Ref <= 0 || value.Edition <= 0 {
		return per.Original{}, roles.ErrConflict
	}
	row := in.materials[value.Ref]
	if row == nil || row.TenantID != x.Doc.TenantID || row.Edition != value.Edition {
		return per.Original{}, roles.ErrConflict
	}
	return per.Original{ID: row.ID, Secret: row.SecretID, Edition: row.Edition, Category: row.Category}, nil
}

// photoAsset 当前照片依据只接受同一资产和版本。
func (x *VerifyWork) photoAsset(form data.EntryForm, field per.PhotoField) (per.Original, error) {
	day := x.Doc.EffectiveOn.Format("2006-01-02")
	request, err := data.CurrentPhoto(x.Doc, field, day, "MANUAL")
	if err != nil {
		return per.Original{}, err
	}
	for _, file := range append(slices.Clone(form.Content.Originals.Files), form.Content.Card) {
		if file.ID == request.Asset && file.Edition == request.Edition {
			return file, nil
		}
	}
	return per.Original{}, roles.ErrConflict
}

// viewLogs 一次批查本次所有查阅键的完整展示记录。
func (x *VerifyWork) viewLogs(ctx context.Context, tx *ent.Tx, keys []string) ([]*ent.HcmPerViewLog, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	d := x.Doc
	return tx.HcmPerViewLog.Query().Where(v.TenantID(d.TenantID), v.BookID(d.BookID), v.UserID(int64(x.Account.UserID)), v.BindingID(x.Actor.BindingID),
		v.Purpose("VERIFY"), v.CaseID(d.CaseID), v.RevisionID(d.RevisionID), v.ReadKeyIn(keys...), v.Phase("VIEWED")).ForUpdate().All(ctx)
}

// matchViewProof 一件只认当前资产、密文和类别，经办代次不同不能复用。
func matchViewProof(rows []*ent.HcmPerViewLog, key string, file per.Original, ownerEpoch int64) (int64, bool) {
	for _, row := range rows {
		if row.ReadKey == key && data.ViewID(row.AssetID, file.ID) && row.SecretID == file.Secret && row.FieldCode == file.Category &&
			data.ViewID(row.OwnerEpoch, ownerEpoch) && row.TaskID == nil && row.PoolID == nil && row.ReviewID == nil {
			return row.ID, true
		}
	}
	return 0, false
}

// phoneProof 手机号只接受同代、同经办且带密封电话说明的人工结论。
func (x *VerifyWork) phoneProof(ctx context.Context, tx *ent.Tx, form data.EntryForm) (int64, error) {
	d := x.Doc
	row, err := tx.HcmPerReview.Query().Where(review.TenantID(d.TenantID), review.BookID(d.BookID), review.RevisionID(d.RevisionID),
		review.Kind("FIELD"), review.ObjectKey("phone"), review.Generation(entryGeneration(form, "phone")), review.State("PASSED"),
		review.MemberID(int64(x.Actor.MemberID)), review.BindingID(x.Actor.BindingID), review.ActorKey(x.Actor.PersonKey),
		review.ProofIDNotNil(), review.ReasonRefNotNil(), review.DecidedAtNotNil()).ForUpdate().Only(ctx)
	if err != nil || row.ProofID == nil {
		return 0, roles.ErrConflict
	}
	return *row.ProofID, nil
}

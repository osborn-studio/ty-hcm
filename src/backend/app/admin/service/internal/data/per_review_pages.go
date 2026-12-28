// 整件核验按当前原件清单批量核对各页授权、传送、展示三段记录。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// EntryPhotoSet 只识别当前修订签署的完整清单，不接受客户端指定页数。
func EntryPhotoSet(doc *ent.HcmPerDocket, item string) (per.OriginalSet, error) {
	var f FormContent
	if doc == nil || json.Unmarshal(doc.Form, &f) != nil || f.Revision != doc.RevisionID {
		return per.OriginalSet{}, ErrViewProof
	}
	if item == "identity.photo" && f.Originals.Valid("APPROVAL") {
		return f.Originals, nil
	}
	if item != "bank.photo" || f.Card.ID <= 0 {
		return per.OriginalSet{}, ErrViewProof
	}
	return f.cardSet()
}

// cardSet 单张与多张卡照都须由当前主卡领起。
func (f FormContent) cardSet() (per.OriginalSet, error) {
	if len(f.Cards) == 0 {
		f.Cards = []per.Original{f.Card}
	}
	if f.Cards[0] != f.Card {
		return per.OriginalSet{}, ErrViewProof
	}
	// 不允许同组卡照夹带其他类别原件。
	for _, file := range f.Cards {
		if file.Category != "BANK_CARD" {
			return per.OriginalSet{}, ErrViewProof
		}
	}
	return per.OriginalSet{Files: f.Cards}, nil
}

// EntryPhotoBasis 完整清单的任何一页变化都要求重核整件。
func EntryPhotoBasis(set per.OriginalSet) string {
	raw, err := json.Marshal(set)
	if err != nil {
		return ""
	}
	return sumText(raw)
}

// EntryPhotoProof 在企业锁内批量加载本件全部原件及用途，一次查齐当前人员的展示记录。
func (r ViewRepo) EntryPhotoProof(ctx context.Context, tx *ent.Tx, q per.ViewRoute, input EntryPhotoCheck) (*ent.HcmPerViewLog, error) {
	if q.Purpose != "VERIFY" || input.Key == "" || len(input.Set.Files) == 0 {
		return nil, ErrViewProof
	}
	first := input.Set.Files[0]
	req := per.ViewRequest{Route: q, Asset: first.ID, Edition: first.Edition}
	f, err := r.current(ctx, tx, req)
	if err != nil {
		return nil, ErrViewProof
	}
	// 各页均属同一原件字段，同一授权，逐件摘要必须与该页单独交付时一致。
	if len(input.Set.Files) > 1 {
		f.set = input.Set
		f.pieces = nil
		if f.load(ctx, r.Store.Uses) != nil || !f.live(ctx) {
			return nil, ErrViewProof
		}
	}
	return f.pageReceipt(ctx, input.Key)
}

// EntryPhotoCheck 清单来自锁内办理稿，页面只提供其中任一展示键。
type EntryPhotoCheck struct {
	Set per.OriginalSet // 全部页
	Key string          // 本次核看键
}

// pageReceipt 所有页面均已核看且提交的键确实属于其中一页。
func (f *viewFrame) pageReceipt(ctx context.Context, key string) (*ent.HcmPerViewLog, error) {
	digests := map[int64]string{}
	for _, piece := range f.pieces {
		one := *f
		one.set.Files = []per.Original{piece.file}
		if one.fingerprint([]viewVersion{piece.version}) != nil {
			return nil, ErrViewProof
		}
		digests[piece.file.ID] = one.digest
	}
	// 范围、经办代次和逐页摘要共同排除旧展示。
	rows, err := baseViews(f.Tx, f.grant.Route).Where(v.OwnerEpoch(f.grant.Route.OwnerEpoch), v.ScopeDigest(f.scope), v.AssetIDNotNil(), v.SetDigestNotNil()).Order(v.ByID()).All(ctx)
	if err != nil {
		return nil, ErrViewProof
	}
	return f.completePages(rows, digests, key)
}

// completePages 当前集合外的作废记录不影响新件，同一件的多个查看键不能拼接阶段。
func (f *viewFrame) completePages(rows []*ent.HcmPerViewLog, digests map[int64]string, key string) (*ent.HcmPerViewLog, error) {
	var selected *ent.HcmPerViewLog
	shown := map[int64]bool{}
	current := currentPages(rows, digests)
	if _, err := f.stages(current); err != nil {
		return nil, ErrViewProof
	}
	for _, row := range current {
		id := *row.AssetID
		// 只有实际展示才计数。
		if row.Phase != "VIEWED" {
			continue
		}
		shown[id] = true
		if row.ReadKey == key {
			selected = row
		}
	}
	if selected == nil || len(shown) != len(f.pieces) {
		return nil, ErrViewProof
	}
	return selected, nil
}

// currentPages 仅参与本版集合的日志需要检查三段顺序。
func currentPages(rows []*ent.HcmPerViewLog, digests map[int64]string) []*ent.HcmPerViewLog {
	var current []*ent.HcmPerViewLog
	for _, row := range rows {
		if digest := digests[*row.AssetID]; digest != "" && digest == *row.SetDigest {
			current = append(current, row)
		}
	}
	return current
}

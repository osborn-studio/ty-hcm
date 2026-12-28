// 入职办理按锁内受控引用核实本代证件和银行卡的七项人工结论，不能把已上传当作已核实。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/per"
)

// EntryReviews 只收紧已核齐套的原件结论，不授权查阅或签发查看凭据。
type EntryReviews struct {
	Store        SecretRepo     // 本次资料判定使用相同的计期和混件依据
	Tenant, Book int64          // 当前登录企业和账套
	Complete     map[int64]bool // 0021 逐修订的原件齐套结果
}

// Require 仅对已接入逐项填写的原单批量查结论，保留旧来源的核看规则。
func (q EntryReviews) Require(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	for id, ok := range q.Complete {
		if ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.Kind("ENTRY"), d.RevisionIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	// 缺一份当前登记即停止，不以旧查询的缓存放行。
	if len(docs) != len(ids) {
		return errSecret
	}
	return q.decisions(ctx, tx, docs)
}

// decisions 本轮材料对应的修订只查一次，旧代和旧依据由每份原单分别核对。
func (q EntryReviews) decisions(ctx context.Context, tx *ent.Tx, docs []*ent.HcmPerDocket) error {
	selected := q.pending(docs)
	if len(selected) == 0 {
		return nil
	}
	// 识别读数本身不能充当已签署的人工结论。
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.RevisionIDIn(slices.Collect(maps.Keys(selected))...),
		r.Kind("FIELD"), r.DecidedAtNotNil(), r.VerdictNotNil()).All(ctx)
	if err != nil {
		return err
	}
	// 原单记录的经办绑定必须仍未结束，换绑后的旧绑定不再承载现行结论。
	open, err := q.openBindings(ctx, tx, selected)
	if err != nil {
		return err
	}
	q.apply(selected, rows, open)
	return q.currentCards(ctx, tx, selected)
}

// pending 待到岗阶段已批准，接手不重开核验；其余原单按修订号选中。
func (q EntryReviews) pending(docs []*ent.HcmPerDocket) map[int64]*ent.HcmPerDocket {
	selected := map[int64]*ent.HcmPerDocket{}
	for _, doc := range docs {
		if doc.Stage != "ARRIVAL" {
			selected[doc.RevisionID] = doc
		}
	}
	return selected
}

// openBindings 原单记录的经办绑定须仍未结束；唯一索引保证它就是该账号当前唯一有效段。
func (q EntryReviews) openBindings(ctx context.Context, tx *ent.Tx, docs map[int64]*ent.HcmPerDocket) (map[int64]bool, error) {
	var ids []int64
	for _, doc := range docs {
		ids = append(ids, doc.OwnerBindingID)
	}
	rows, err := tx.HcmPersonBinding.Query().Where(b.IDIn(ids...), b.EndedAtIsNil()).All(ctx)
	if err != nil {
		return nil, err
	}
	open := make(map[int64]bool, len(rows))
	for _, row := range rows {
		open[row.ID] = true
	}
	return open, nil
}

// apply 资料齐套与资料核实必须同属原修订，照片或入职日换版须重新核实。
func (q EntryReviews) apply(docs map[int64]*ent.HcmPerDocket, rows []*ent.HcmPerReview, open map[int64]bool) {
	byID := map[int64][]*ent.HcmPerReview{}
	for _, row := range rows {
		if _, ok := byID[row.RevisionID]; !ok {
			byID[row.RevisionID] = nil
		}
		if row.State != "INVALID" && CurrentEntryReviewer(docs[row.RevisionID], row) {
			byID[row.RevisionID] = append(byID[row.RevisionID], row)
		}
	}
	for id, doc := range docs {
		// 没有逐项填写的旧单沿用原件核看，有照片核验记录时仍须核经办。
		if !needsEntryReview(doc) {
			if history, ok := byID[id]; ok {
				q.Complete[id] = open[doc.OwnerBindingID] && legacyPhotos(doc, history)
			}
			delete(docs, id)
			continue
		}
		// 有逐项填写的原单始终核对完整项目，原单记录的经办绑定须仍是现行绑定。
		q.Complete[id] = open[doc.OwnerBindingID] && q.reviewedModern(doc, byID[id])
	}
}

// reviewPass 只认逐项新入口写入的通过结论。
func reviewPass(row *ent.HcmPerReview) bool {
	return row.State == "PASSED" && row.Verdict != nil && *row.Verdict == "CONFIRMED"
}

// reviewItemFields 逐项键到照片对照字段，未知键不参与照片对照。
var reviewItemFields = map[string]per.PhotoField{
	"name": per.IDName, "identity.kind": per.IDType, "identity.number": per.IDNumber, "identity.expiry": per.IDExpiry,
	"bank.name": per.CardBank, "bank.number": per.CardNumber, "bank.holder": per.CardHolder,
}

// reviewPhotoItems 照片字段到逐项键，旧照片记录仍按原字段名识别。
var reviewPhotoItems = map[per.PhotoField]string{
	per.IDName: "name", per.IDType: "identity.kind", per.IDNumber: "identity.number", per.IDExpiry: "identity.expiry",
	per.CardBank: "bank.name", per.CardNumber: "bank.number", per.CardHolder: "bank.holder",
}

// reviewedModern 新入口要求全部必核项在当前代次通过，照片项同时具备来源和本项依据。
func (q EntryReviews) reviewedModern(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview) bool {
	if doc.EffectiveOn == nil {
		return false
	}
	var form EntryForm
	// 同版表单必须可解码且属于本修订，未知键不放行。
	if json.Unmarshal(doc.Form, &form.Content) != nil || form.Content.Revision != doc.RevisionID {
		return false
	}
	// 七项照片对照先逐项核对当前版本和依据。
	if !modernPhotos(doc, rows) {
		return false
	}
	// 其余必核项按登记表和材料是否存在展开。
	return modernItems(doc, rows, form)
}

// modernPhotos 七项照片对照均须有当前版本、完整依据和本项原件来源。
func modernPhotos(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview) bool {
	day := doc.EffectiveOn.Format(time.DateOnly)
	for _, field := range []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder} {
		// 任一项当前照片版本无有效结论即不放行。
		j, err := CurrentPhoto(doc, field, day, "MANUAL")
		if err != nil || !photoRowChecked(rows, j) {
			return false
		}
	}
	return true
}

// modernItems 非照片对照项按现行代次逐项核对，未知或退回项均阻断送审。
func modernItems(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview, form EntryForm) bool {
	registration := form.Content.Fields["registration"].Ref > 0
	materials := form.Content.Fields["materials"].Ref > 0
	for _, key := range per.EntryReviewItems(registration, materials) {
		// 照片对照字段已在前一阶段按版本核对，避免重复计数。
		if reviewPhotoField(key) != "" {
			continue
		}
		if !itemRowChecked(doc, rows, key, form) {
			return false
		}
	}
	return true
}

// reviewPhotoField 逐项键到照片字段的映射，空值表示非照片比对项。
func reviewPhotoField(key string) per.PhotoField { return reviewItemFields[key] }

// photoRowChecked 同一项照片结论须绑定当前照片版本、完整依据和本项原件来源。
func photoRowChecked(rows []*ent.HcmPerReview, j per.PhotoRequest) bool {
	for _, row := range rows {
		// 新表单只认逐项键及当前代次，拒绝拼入旧来源。
		if row.Generation != j.Generation || row.BasisDigest != j.Basis || !reviewPass(row) {
			continue
		}
		if row.MemberID <= 0 || row.BindingID <= 0 || row.CommandID <= 0 || row.DecidedAt == nil || row.SourceKey == nil {
			continue
		}
		if row.ObjectKey != reviewItemKey(j.Field) || !confirmedExpiry(row, j.Field) {
			continue
		}
		if *row.SourceKey == fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition) {
			return true
		}
	}
	return false
}

// confirmedExpiry 到期结论必须包含明确选择，已过期同时保留密封说明。
func confirmedExpiry(row *ent.HcmPerReview, field per.PhotoField) bool {
	if field != per.IDExpiry {
		return true
	}
	return row.PhotoState != nil && (*row.PhotoState == "CURRENT" || *row.PhotoState == "EXPIRED" && row.ReasonRef != nil)
}

// reviewItemKey 新入口的照片字段使用资料目录项目键。
func reviewItemKey(field per.PhotoField) string { return reviewPhotoItems[field] }

// itemRowChecked 非照片比对项按当前代次和本项凭据逐项核实。
func itemRowChecked(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview, key string, form EntryForm) bool {
	generation := form.Content.ReviewGeneration(key)
	for _, row := range rows {
		if itemRowMatch(row, doc, key, generation) {
			return true
		}
	}
	return false
}

// itemRowMatch 一条现行结论只匹配本项、本代和对应归属凭据。
func itemRowMatch(row *ent.HcmPerReview, doc *ent.HcmPerDocket, key string, generation int32) bool {
	if row.ObjectKey != key || row.Generation != generation || !reviewPass(row) {
		return false
	}
	if row.MemberID <= 0 || row.BindingID <= 0 || row.CommandID <= 0 || row.DecidedAt == nil || !digestOK(row.BasisDigest) {
		return false
	}
	return itemProofOK(row, key, doc)
}

// itemProofOK 手机项必须有密封说明，整件照片来源须仍在当前表单。
func itemProofOK(row *ent.HcmPerReview, key string, doc *ent.HcmPerDocket) bool {
	switch key {
	case "phone":
		return row.ReasonRef != nil
	case "identity.photo", "bank.photo":
		set, err := EntryPhotoSet(doc, key)
		return err == nil && row.BasisDigest == EntryPhotoBasis(set) && sourceInFiles(row.SourceKey, doc, key == "bank.photo")
	case "registration", "materials":
		return materialRowOK(row, key, doc)
	default:
		return true
	}
}

// materialRowOK 有原件时来源须仍指向当前材料版本，无原件时须留密封依据。
func materialRowOK(row *ent.HcmPerReview, key string, doc *ent.HcmPerDocket) bool {
	if row.SourceKey == nil {
		return row.ReasonRef != nil && EntryMaterialNote(doc, key)
	}
	file, ok := EntryFieldOriginal(doc, key)
	return ok && *row.SourceKey == fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition)
}

// sourceInFiles 照片项保留的原件来源必须仍在当前办理稿中。
func sourceInFiles(source *string, doc *ent.HcmPerDocket, card bool) bool {
	if source == nil || doc == nil {
		return false
	}
	var content struct {
		Originals per.OriginalSet `json:"originals"` // 证件原件集
		Cards     []per.Original  `json:"cards"`     // 全部卡照
		Card      per.Original    `json:"card"`      // 整卡原件
	}
	if json.Unmarshal(doc.Form, &content) != nil {
		return false
	}
	// 整组卡照和合并证件分别按各自来源查找。
	if card && len(content.Cards) > 0 {
		content.Originals.Files = content.Cards
	} else if card {
		return content.Card.ID > 0 && *source == fmt.Sprintf("ASSET/%d/%d", content.Card.ID, content.Card.Edition)
	}
	return inPhotoFiles(*source, content.Originals.Files)
}

// inPhotoFiles 版本和编号必须指向同一件原件。
func inPhotoFiles(source string, files []per.Original) bool {
	for _, file := range files {
		if source == fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition) {
			return true
		}
	}
	return false
}

// needsEntryReview 已启用受控安排、原件归单或七项填写时不再接受旧附件证明。
func needsEntryReview(doc *ent.HcmPerDocket) bool {
	var form map[string]json.RawMessage
	return json.Unmarshal(doc.Form, &form) != nil || form["offer"] != nil || form["pictures"] != nil || form["comparisons"] != nil
}

// currentCards 证件已由 0021 单独核对。提交还要批量复查卡照的本单归属和期限，不向审批人交付卡照。
func (q EntryReviews) currentCards(ctx context.Context, tx *ent.Tx, docs map[int64]*ent.HcmPerDocket) error {
	if len(docs) == 0 {
		return nil
	}
	if err := q.Store.EntryMaterials(q.Tenant, "NAME", "ID", "CARD", "PHONE", "REASON"); err != nil {
		return err
	}
	batch := q.cardBatch(docs)
	if len(batch.assets) == 0 {
		return nil
	}
	// 与审批整套原件共用同一个批查、混件判定和时钟。
	rows, err := batch.metadata(ctx, tx, q.Store.Uses)
	if err != nil {
		return err
	}
	for id, set := range batch.sets {
		q.Complete[id] = rows.complete(ctx, docs[id], set)
	}
	return nil
}

// cardBatch 仅收集已全部核实的卡照，缺少任一资料引用即不齐套。
func (q EntryReviews) cardBatch(docs map[int64]*ent.HcmPerDocket) originalBatch {
	batch := originalBatch{tenant: q.Tenant, sets: map[int64]per.OriginalSet{}}
	for id, doc := range docs {
		if q.Complete[id] && !batch.cards(doc) {
			q.Complete[id] = false
		}
	}
	return batch
}

// cards 只接受当前签署的整组银行卡照片，主核验件必须在其内。
func (b *originalBatch) cards(doc *ent.HcmPerDocket) bool {
	var form struct {
		Card  per.Original   `json:"card"`  // 比对件
		Cards []per.Original `json:"cards"` // 全部本版照片
	}
	if json.Unmarshal(doc.Form, &form) != nil {
		return false
	}
	// 填写稿只有一个整卡槽，按签署时的槽位及修订核对。多件格式仍需要完整目录。
	if len(form.Cards) == 0 && singleEntryCard(doc, form.Card) {
		form.Cards = []per.Original{form.Card}
	}
	if len(form.Cards) == 0 || form.Card != form.Cards[0] {
		return false
	}
	if !b.attachCards(doc.RevisionID, form.Cards) {
		return false
	}
	b.attachMaterials(doc)
	return true
}

// attachCards 整组卡照均须各自通过同一修订的范围和时效核验。
func (b *originalBatch) attachCards(rev int64, cards []per.Original) bool {
	for _, file := range cards {
		if file.Category != "BANK_CARD" {
			return false
		}
		b.assets = append(b.assets, file.ID)
		b.secrets = append(b.secrets, file.Secret)
	}
	b.sets[rev] = per.OriginalSet{Files: cards}
	return true
}

// singleEntryCard 缺少整组清单时只识别原生单槽，不能将不完整的多件原单当作单件。
func singleEntryCard(doc *ent.HcmPerDocket, card per.Original) bool {
	var raw map[string]json.RawMessage
	if json.Unmarshal(doc.Form, &raw) != nil || raw["pictures"] != nil || raw["cards"] != nil {
		return false
	}
	var f FormContent
	if json.Unmarshal(doc.Form, &f) != nil || f.Revision != doc.RevisionID || f.Offer <= 0 || card.ID <= 0 {
		return false
	}
	field := f.Fields["bank.photo"]
	if field.Ref != card.ID || field.Edition <= 0 || card.Scope != entryUse(doc, 0, "bank.photo/BANK_CARD/1").Scope {
		return false
	}
	// 三项核验均须对应这张卡，不接受缺任何一项的借件。
	for _, key := range []per.PhotoField{per.CardBank, per.CardHolder, per.CardNumber} {
		if f.Comparisons[key].Asset != card.ID {
			return false
		}
	}
	return true
}

// attachMaterials 核验通过后至送审批准前，登记表和材料仍须在本单归属和可读期内。
func (b *originalBatch) attachMaterials(doc *ent.HcmPerDocket) {
	set := b.sets[doc.RevisionID]
	for _, item := range []string{"registration", "materials"} {
		file, ok := EntryFieldOriginal(doc, item)
		if !ok {
			continue
		}
		b.assets = append(b.assets, file.ID)
		b.secrets = append(b.secrets, file.Secret)
		set.Files = append(set.Files, file)
	}
	b.sets[doc.RevisionID] = set
}

// VerifiedAttachments 只提取本修订已通过的两类原件项目，沿用送审时的代次、经办和来源核对。
func VerifiedAttachments(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) ([]string, error) {
	var keys []string
	for _, key := range []string{"registration", "materials"} {
		if _, ok := EntryFieldOriginal(doc, key); ok {
			keys = append(keys, key)
		}
	}
	// 普通入职单不增加核验记录查询。
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(doc.TenantID), r.BookID(doc.BookID),
		r.RevisionID(doc.RevisionID), r.Kind("FIELD"), r.ObjectKeyIn(keys...), r.State("PASSED")).All(ctx)
	if err != nil {
		return nil, err
	}
	return verifiedAttachmentKeys(doc, keys, rows), nil
}

// verifiedAttachmentKeys 旧代和前任经办结论不用于当前审批，也不从附件有无推断已核验。
func verifiedAttachmentKeys(doc *ent.HcmPerDocket, keys []string, rows []*ent.HcmPerReview) []string {
	var form EntryForm
	if json.Unmarshal(doc.Form, &form.Content) != nil || form.Content.Revision != doc.RevisionID {
		return nil
	}
	rows = slices.DeleteFunc(rows, func(row *ent.HcmPerReview) bool { return !CurrentEntryReviewer(doc, row) })
	// 按登记表、其他材料的稳定顺序输出，不带出核验依据。
	return slices.DeleteFunc(keys, func(key string) bool { return !itemRowChecked(doc, rows, key, form) })
}

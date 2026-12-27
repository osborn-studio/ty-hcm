// 入职办理按锁内受控引用核实本代证件和银行卡的七项人工结论，不能把已上传当作已核实。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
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
	var ids []int64
	selected := map[int64]*ent.HcmPerDocket{}
	for _, doc := range docs {
		if needsEntryReview(doc) {
			ids = append(ids, doc.RevisionID)
			selected[doc.RevisionID] = doc
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// 识别读数本身不能充当已签署的人工结论。
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.RevisionIDIn(ids...), r.Kind("FIELD"),
		r.DecidedAtNotNil(), r.VerdictNotNil()).All(ctx)
	if err != nil {
		return err
	}
	q.apply(selected, rows)
	return q.currentCards(ctx, tx, selected)
}

// apply 资料齐套与资料核实必须同属原修订，照片或入职日换版须重新核实。
func (q EntryReviews) apply(docs map[int64]*ent.HcmPerDocket, rows []*ent.HcmPerReview) {
	byID := map[int64][]*ent.HcmPerReview{}
	for _, row := range rows {
		byID[row.RevisionID] = append(byID[row.RevisionID], row)
	}
	for id, doc := range docs {
		rows := byID[id]
		if modernReview(rows) {
			q.Complete[id] = q.reviewedModern(doc, rows)
		} else {
			q.Complete[id] = reviewedEntry(doc, rows)
		}
	}
}

// modernReview 逐项新入口写入的结论带 PASSED 或非照片项目键，须按全部必核项收紧。
func modernReview(rows []*ent.HcmPerReview) bool {
	for _, row := range rows {
		if row.State == "PASSED" || !photoFieldKey(row.ObjectKey) {
			return true
		}
	}
	return false
}

// photoFieldKey 旧照片核验以照片字段名为对象键，其余键均为逐项核验项目。
func photoFieldKey(key string) bool {
	switch per.PhotoField(key) {
	case per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder:
		return true
	}
	return false
}

// reviewPass 通过结论兼容旧照片 PASS 与新逐项 PASSED/CONFIRMED。
func reviewPass(row *ent.HcmPerReview) bool {
	if row.State == "PASS" {
		return true
	}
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
		// 旧照片记录与逐项键均按同一字段和当前版本匹配。
		if row.Generation != j.Generation || row.BasisDigest != j.Basis || !reviewPass(row) {
			continue
		}
		if row.MemberID <= 0 || row.BindingID <= 0 || row.CommandID <= 0 || row.DecidedAt == nil || row.SourceKey == nil {
			continue
		}
		if row.ObjectKey != string(j.Field) && row.ObjectKey != reviewItemKey(j.Field) {
			continue
		}
		if *row.SourceKey == fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition) {
			return true
		}
	}
	return false
}

// reviewItemKey 新入口的照片字段使用资料目录项目键。
func reviewItemKey(field per.PhotoField) string { return reviewPhotoItems[field] }

// itemRowChecked 非照片比对项按当前代次和本项凭据逐项核实。
func itemRowChecked(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview, key string, form EntryForm) bool {
	generation := form.Content.Fields[key].Edition
	if generation <= 0 {
		generation = 1
	}
	for _, row := range rows {
		if itemRowMatch(row, doc, key, int32(generation)) {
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
	case "identity.photo":
		return sourceInFiles(row.SourceKey, doc, false)
	case "bank.photo":
		return sourceInFiles(row.SourceKey, doc, true)
	default:
		return true
	}
}

// sourceInFiles 照片项保留的原件来源必须仍在当前办理稿中。
func sourceInFiles(source *string, doc *ent.HcmPerDocket, card bool) bool {
	if source == nil || doc == nil {
		return false
	}
	var content struct {
		Originals per.OriginalSet `json:"originals"` // 证件原件集
		Card      per.Original    `json:"card"`      // 整卡原件
	}
	if json.Unmarshal(doc.Form, &content) != nil {
		return false
	}
	if card {
		return content.Card.ID > 0 && *source == fmt.Sprintf("ASSET/%d/%d", content.Card.ID, content.Card.Edition)
	}
	for _, file := range content.Originals.Files {
		if *source == fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition) {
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

// reviewedEntry 重新取完整字段及原件，不从已写的审核记录推断应核项目。
func reviewedEntry(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview) bool {
	if doc.EffectiveOn == nil {
		return false
	}
	fields := []per.PhotoField{per.IDName, per.IDNumber, per.IDType, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder}
	var required []per.PhotoVersion
	var reviews []per.PhotoConclusion
	day := doc.EffectiveOn.Format(time.DateOnly)
	for _, field := range fields {
		j, err := CurrentPhoto(doc, field, day, "MANUAL")
		if err != nil {
			return false
		}
		required = append(required, j.PhotoVersion)
		// 同一项任何一处依据变化都不得沿用原审核。
		for _, row := range rows {
			if matchesReview(row, j) {
				reviews = append(reviews, per.PhotoConclusion{PhotoVersion: j.PhotoVersion, Choice: row.State})
			}
		}
	}
	return per.VerifiedPhotos(required, reviews) != ""
}

// matchesReview 审核命令、实际核实人、代次、照片版及完整比对依据须同时存在。
func matchesReview(row *ent.HcmPerReview, j per.PhotoRequest) bool {
	return row.ObjectKey == string(j.Field) && row.Generation == j.Generation && row.BasisDigest == j.Basis && row.MemberID > 0 &&
		row.BindingID > 0 && row.CommandID > 0 && row.SourceKey != nil && *row.SourceKey == fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition)
}

// currentCards 证件已由 0021 单独核对。提交还要批量复查卡照的本单归属和期限，不向审批人交付卡照。
func (q EntryReviews) currentCards(ctx context.Context, tx *ent.Tx, docs map[int64]*ent.HcmPerDocket) error {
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
	return b.attachCards(doc.RevisionID, form.Cards)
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

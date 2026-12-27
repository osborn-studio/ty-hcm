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
		r.SourceKeyNotNil(), r.DecidedAtNotNil(), r.VerdictNotNil()).All(ctx)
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
		q.Complete[id] = reviewedEntry(doc, byID[id])
	}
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

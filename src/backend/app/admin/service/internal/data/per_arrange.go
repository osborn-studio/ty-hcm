// 修改安排仅替换当前受控引用，保留每次核验的原人和历史证据。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// canArrange 仅对未冻结的三个阶段开放。
func canArrange(stage string) bool {
	return stage == "FILL" || stage == "VERIFY" || stage == "RETURNED"
}

// ReplaceOffer 本次命令经原单和本人入口双重核对后才能改安排。
func (q EntryReviewCommand) ReplaceOffer(ctx context.Context, tx *ent.Tx, store SecretRepo, offer per.EntryOffer) (*ent.HcmPerDocket, error) {
	k, err := q.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !canArrange(k.row.Stage) || q.Action != "ARRANGE" || k.row.CompanyKey != offer.Company {
		return nil, roles.ErrConflict
	}
	// 只从被锁定的当前办理稿装入旧安排。
	f, err := q.draft(ctx, tx, k)
	if err != nil {
		return nil, err
	}
	a := arrangedForm{form: f.EntryForm, store: int64(offer.Store), command: q.Command, doc: k.row}
	if err = a.compare(ctx, tx, store, offer); err != nil {
		return nil, err
	}
	return q.saveArrangement(ctx, tx, k, a)
}

// compare 仅从本单已核准的版本比较变化。
func (a *arrangedForm) compare(ctx context.Context, tx *ent.Tx, store SecretRepo, offer per.EntryOffer) error {
	cap := EntryCapacity{Doc: a.doc, Offer: a.form.Content.Offer}
	old, err := cap.Approved(ctx, tx, store)
	if err != nil {
		return err
	}
	next, err := normalizedOffer(offer)
	if err != nil {
		return err
	}
	// 原安排不变，本次安排和本次用途一起落库。
	ref, err := store.saveArrangement(ctx, tx, issuedUse(cap.Doc, a.command, "OFFER"), offer)
	if err != nil {
		return err
	}
	a.old, a.next = old.Arrangement, next.Arrangement
	a.form.Content.Offer = ref.ID
	a.form.reviseArrangement(a.old, a.next)
	return nil
}

// arrangedForm 持有变更前后的业务依据，仅在当前事务比较。
type arrangedForm struct {
	doc     *ent.HcmPerDocket    // 被锁定的当前单
	command int64                // 本次受理编号
	form    EntryForm            // 修改后的表单
	old     per.EntryArrangement // 原安排
	next    per.EntryArrangement // 目标安排
	store   int64                // 已核准门店
}

// saveArrangement 使用本次命令建立单独的密文与保留用途。
func (r SecretRepo) saveArrangement(ctx context.Context, tx *ent.Tx, use SecretUse, v per.EntryOffer) (SecretRef, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return SecretRef{}, err
	}
	defer clear(raw)
	return r.Write(ctx, tx, SecretWrite{Use: use, Item: "OFFER", Plain: raw})
}

// reviseArrangement 员工看不到工资组和免占依据，只有本人可见安排发生变化才要求重认。
func (f *EntryForm) reviseArrangement(old, next per.EntryArrangement) {
	if f.Stage == "FILL" {
		return
	}
	if old == next {
		if f.Stage == "RETURNED" {
			f.Stage = "VERIFY"
		}
		return
	}
	// 不重开任何已核个人字段，命令只允许确认当前密封安排。
	f.Stage, f.Allowed, f.Content.Truth = "SUPPLEMENT", nil, 0
	if f.Content.Returns == nil {
		f.Content.Returns = map[string]FormReturn{}
	}
	f.Content.Returns["arrangement"] = FormReturn{ReadOnly: true, Edition: f.Content.Offer}
}

// ArrangementConfirmation 只允许确认系统生成且仍为当前版本的只读安排。
func (c FormContent) ArrangementConfirmation(key string) bool {
	item := c.Returns[key]
	return key == "arrangement" && item.ReadOnly && item.Reason == 0 && len(item.More) == 0 && c.Offer > 0 && item.Edition == c.Offer
}

// saveArrangement 日期变化只触发原有有效期依赖，其他资料沿用原版。
func (q EntryReviewCommand) saveArrangement(ctx context.Context, tx *ent.Tx, k reviewDocket, a arrangedForm) (*ent.HcmPerDocket, error) {
	f := &a.form
	if a.next.Start != a.old.Start {
		scope := entryReviewScope{tenant: q.Tenant, book: q.Book, revision: q.Target.Revision}
		if err := scope.invalidateItems(ctx, tx, map[string]int64{"start": f.Content.Offer}, &f.Content); err != nil {
			return nil, err
		}
	}
	return q.persistArrangement(ctx, tx, k, a)
}

// persistArrangement 切到补交时沿用原代录确认的换代路径。
func (q EntryReviewCommand) persistArrangement(ctx context.Context, tx *ent.Tx, k reviewDocket, a arrangedForm) (*ent.HcmPerDocket, error) {
	f := a.form
	k.keepProxyRenewal(&f)
	payload, err := entryFormBytes(f)
	if err != nil {
		return nil, err
	}
	// 办理日期与安排起日同步更新。
	day, err := time.Parse(time.DateOnly, a.next.Start)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	u := q.docketUpdate(tx, k, f, payload).SetEffectiveOn(day).SetOrgID(a.store)
	if f.Stage != k.row.Stage {
		k.writer(u, f)
	}
	return u.Save(ctx)
}

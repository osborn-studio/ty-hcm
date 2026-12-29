// 校验逐项补交版次，密封、本人确认留证与原单切步由同一事务提交。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SaveEntryForm 在核准本人资料和提交完整性后持锁写入。
func SaveEntryForm(ctx context.Context, tx *ent.Tx, w SelfWrite) error {
	f, err := LoadEntryForm(ctx, tx, w.Session, w.At)
	if err != nil {
		return err
	}
	if !f.Writable || f.Target != w.Target || !digestOK(w.Digest) {
		return roles.ErrConflict
	}
	if f.Content.Revision != 0 && len(w.Values) > 0 {
		return roles.ErrForbidden
	}
	return w.saveForm(ctx, tx, f)
}

// saveForm 真实密封和补交共用逐项写权限、核验失效和提交校验。
func (w SelfWrite) saveForm(ctx context.Context, tx *ent.Tx, f EntryForm) error {
	if err := w.merge(f); err != nil {
		return err
	}
	// 恢复在职后，已补齐的系统缺件不再开放重复填写。
	if f.shared && f.Mode == "SELF" && !f.Content.Retake {
		f.Content.finishSharedPhotos()
	}
	// 修改后关联核验逐项失效，不可再用旧原件结论。
	k := entryReviewScope{tenant: int64(w.Session.Tenant), book: w.Session.Book, revision: w.Target.Revision}
	if err := k.invalidateItems(ctx, tx, w.Values, &f.Content); err != nil {
		return err
	}
	return w.finish(ctx, tx, f)
}

// verifyTruth 本人只能使用同修订本人留下的声明，不接受代办、其他原单或历史绑定。
func (w SelfWrite) verifyTruth(ctx context.Context, tx *ent.Tx) error {
	s := w.Session
	b, err := tx.HcmPersonBinding.Get(ctx, s.Binding)
	if err != nil {
		return err
	}
	if b.UserID != int64(s.User) || b.EndedAt != nil || b.BoundAt.After(w.At) {
		return roles.ErrConflict
	}
	// 读取时已由本人入口核对账号、成员、账号代次及该绑定。
	k := reviewProofScope{tenant: int64(s.Tenant), book: s.Book, revision: w.Target.Revision, member: int64(s.Member), binding: s.Binding, actor: b.PersonKey}
	return k.verify(ctx, tx, w.Truth)
}

// finish 只有本版真实勾选才可切到核验。
func (w SelfWrite) finish(ctx context.Context, tx *ent.Tx, f EntryForm) error {
	f.Content.Truth = w.Truth
	if w.Submit {
		// 先核本人的真实勾选，再复核要求重认的只读资料。
		if err := w.verifyTruth(ctx, tx); err != nil {
			return err
		}
		if !f.CompleteReturns(w.Confirm) {
			return roles.ErrConflict
		}
		f.Content.Returns = nil
	}
	raw, err := json.Marshal(f.Content)
	if err != nil {
		return err
	}
	return w.persist(ctx, tx, raw)
}

// merge 不接受旧引用冒充新版本，不为未改项增加版次。
func (w SelfWrite) merge(f EntryForm) error {
	if w.Submit && w.Truth <= 0 || !w.Submit && (w.Truth != 0 || len(w.Values) == 0 || len(w.Confirm) > 0) {
		return roles.ErrInvalid
	}
	for key, ref := range w.Values {
		old := f.Content.Fields[key]
		if !f.CanEdit(key) || ref <= 0 || ref == old.Ref {
			return roles.ErrInvalid
		}
		f.Content.Fields[key] = FormValue{Ref: ref, Edition: old.Edition + 1, Source: "SELF"}
	}
	return nil
}

// CompleteReturns 补交项必须已有新版本，只读项必须逐一认可当前版本。
func (f EntryForm) CompleteReturns(confirm map[string]int64) bool {
	if f.Stage == "SUPPLEMENT" && len(f.Content.Returns) == 0 {
		return false
	}
	checked := 0
	for key, item := range f.Content.Returns {
		if !f.returned(key, item, confirm[key]) {
			return false
		}
		// 允许先保存补件、再次打开才勾选提交。
		if item.ReadOnly {
			checked++
		}
	}
	return checked == len(confirm)
}

// returned 确认项核同一版，修改项核更高版。
func (f EntryForm) returned(key string, item FormReturn, confirmed int64) bool {
	// 用工安排单独确认，不开放本人改写。
	if f.Content.ArrangementConfirmation(key) {
		return confirmed == item.Edition
	}
	current := f.Content.Fields[key]
	if !entryField(key) || item.Reason <= 0 && !f.Content.SharedConfirmation(key) && !f.Content.requiresRecollection(key) || current.Ref <= 0 || current.Edition <= 0 {
		return false
	}
	if item.ReadOnly {
		return confirmed == current.Edition && item.Edition == current.Edition
	}
	return current.Edition > item.Edition && f.CanEdit(key)
}

// persist 比较填写代及持有版本，切换步骤时收回原页面写资格。
func (w SelfWrite) persist(ctx context.Context, tx *ent.Tx, raw []byte) error {
	s, t := w.Session, w.Target
	update := tx.HcmPerDocket.Update().Where(d.TenantID(int64(s.Tenant)), d.BookID(s.Book), d.CaseID(s.Case),
		d.RevisionID(t.Revision), d.FillEpoch(t.Epoch), d.Version(t.Version), d.FillMode("SELF"), d.StageIn("FILL", "SUPPLEMENT")).
		SetForm(raw).SetBasisDigest(w.Digest).AddVersion(1).SetUpdatedAt(w.At)
	// 旧候选集不得覆盖新的身份信息。
	if entryMatchChanged(w.Values) {
		if err := w.expireNames(ctx, tx); err != nil {
			return err
		}
		update.AddMatchEpoch(1)
	}
	if w.Submit {
		update.SetStage("VERIFY").AddFillEpoch(1).SetAllowedFields([]byte("[]")).ClearWriterRef()
	}
	n, err := update.Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return w.committed(ctx, tx, err)
}

// committed 本人提交时按已核姓名证件查重并留当前代证据，送审不补写。
func (w SelfWrite) committed(ctx context.Context, tx *ent.Tx, err error) error {
	if err != nil || !w.Submit {
		return err
	}
	return w.settleEntryNames(ctx, tx)
}

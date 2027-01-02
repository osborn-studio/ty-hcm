// 最后一份工作截止后，本人重新登录，逐项重认本单合法副本并重拍证件和卡。
package data

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NeedsRetake 由锁内实时在职集合和旧稿来源共同判定，仅影响本人仍能补交的单。
func (f EntryForm) NeedsRetake() bool {
	if f.Mode != "SELF" || f.shared || f.Content.Retake {
		return false
	}
	switch f.Stage {
	case "FILL", "SUPPLEMENT", "VERIFY", "RETURNED":
		return f.Content.independentValues() != nil
	}
	return false
}

// StartRetake 先在旧代次上合并原单补交项，再使所有旧会话失效，返回本人是否要重新登录。
func (e SelfEntry) StartRetake(ctx context.Context, tx *ent.Tx) (bool, error) {
	if !e.Form.NeedsRetake() {
		return false, roles.ErrConflict
	}
	at := time.Now().UTC()
	k := reviewDocket{row: e.Row, self: entryWriter(e.Access)}
	changed := e.Form.retakeItems()
	if err := e.Form.Content.retireOriginals(ctx, tx, e.Row.TenantID); err != nil {
		return false, err
	}
	q := EntryReviewCommand{Target: e.Form.Target, OwnerEpoch: e.Row.OwnerEpoch, At: at, Values: changed}
	if err := k.refreshShared(ctx, tx, &e.Form, q); err != nil {
		return false, err
	}
	ended, err := e.loginEnded(ctx, tx)
	if err != nil || ended {
		return false, err
	}
	return true, e.renewAccess(ctx, tx, at)
}

// renewAccess 与补交基线一起提升账号代次，旧票据不能继续处理。
func (e SelfEntry) renewAccess(ctx context.Context, tx *ent.Tx, at time.Time) error {
	// 只同步同一已核账号、成员和绑定的原有入口，不激活已失效或换绑记录。
	a := e.Access
	if err := tx.HcmAccountEpoch.UpdateOneID(a.UserID).Where(epoch.Version(a.Epoch)).SetInvalidatedAt(at).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	n, err := tx.HcmPerEntryAccess.Update().Where(access.TenantID(a.TenantID), access.UserID(a.UserID), access.MemberID(a.MemberID),
		access.BindingID(e.binding()), access.Epoch(a.Epoch), access.StateNEQ("INVALID")).AddEpoch(1).AddVersion(1).Save(ctx)
	if err == nil && n == 0 {
		return roles.ErrConflict
	}
	return err
}

// retakeItems 每次在职转截止只取一次基线，旧核验、真实性声明和两类原件同时失效。
func (f *EntryForm) retakeItems() map[string]int64 {
	c := &f.Content
	if c.Returns == nil {
		c.Returns = map[string]FormReturn{}
	}
	c.Retake, c.Truth = true, 0
	changed := map[string]int64{}
	// 原只读项逐个绑定重认版本，保留已有退回说明。
	for key, v := range c.Fields {
		if sharedField(key) && v.Source == "SHARED" {
			r := c.Returns[key]
			r.ReadOnly, r.Edition = true, v.Edition
			c.Returns[key], changed[key] = r, v.Ref
		}
	}
	f.requireRetake(changed)
	if f.Stage != "FILL" {
		f.Stage = "SUPPLEMENT"
	}
	return changed
}

// RetakePhoto 系统重拍没有手工退回原因，只允许两种既定槽位。
func (c FormContent) RetakePhoto(key string) bool {
	r, exists := c.Returns[key]
	return c.Retake && exists && !r.ReadOnly && r.Reason == 0 && (key == "identity.photo" || key == "bank.photo")
}

// priorValue 截止后只用本修订原已取得的独立用途，不再访问其他公司的工作用途。
func (r selfSharedRead) priorValue(key string) (string, error) {
	d := r.entry.Row
	field, item := entrySecretScope(key)
	if key == "identity.kind" {
		field, item = "identity.number", "ID"
	}
	v := r.entry.Form.Content.Fields[key]
	row, err := r.tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.ID(v.Ref), entrySecrets(d), s.Item(item),
		s.EraseState("OPEN"), s.PurgedAtIsNil(), s.EraseEpoch(0), s.CipherNotNil()).ForShare().Only(r.ctx)
	if err != nil {
		return "", err
	}
	// 原始公司工作已经结束，重新校验本修订独立保留的用途。
	if err = (entryUseCheck{r.store, d}).require(r.ctx, r.tx, row, "shared/"+field); err != nil {
		return "", err
	}
	if key == "identity.kind" {
		return r.kind(row)
	}
	return r.value(key, row)
}

// confirmedCopy 只在本人确认所有旧版并换齐两类照片后，按本次声明重新密封独立原值。
func (e SelfEntry) confirmedCopy(ctx context.Context, w SelfWriteContext, confirm map[string]int64) error {
	if !e.Form.CompleteReturns(confirm) || e.Form.shared {
		return roles.ErrConflict
	}
	w.Store.Session = e.Actor()
	values, err := e.Values(ctx, w.TX, w.Store)
	if err != nil {
		return err
	}
	// 新密文属于本次声明命令，历史资料与核验按原版保留。
	f := materialForm{EntryForm: e.Form, row: e.Row}
	m := EntryMaterials{Store: w.Store, Command: w.Command, Write: SelfWrite{Session: e.Scope(), Target: f.Target, Store: w.Store, Submit: true, Values: map[string]int64{}}}
	if err = m.copyConfirmed(ctx, w.TX, &f, values); err != nil {
		return err
	}
	next, err := m.updated(&f)
	if err != nil {
		return err
	}
	return e.signCopy(ctx, w, next, f)
}

// signCopy 逐项重认已通过后，真实性证据必须和独立副本使用同一摘要。
func (e SelfEntry) signCopy(ctx context.Context, w SelfWriteContext, next SelfWrite, f materialForm) error {
	var err error
	// 仅替换已确认的密文引用，原提交签署链和逐项失效照常执行。
	next.Truth, err = e.truthProof(ctx, w, next.Session, next.Digest)
	if err != nil {
		return err
	}
	if err = next.verifyTruth(ctx, w.TX); err != nil {
		return err
	}
	f.Content.Returns, f.Content.Truth = nil, next.Truth
	raw, err := json.Marshal(f.Content)
	if err != nil {
		return err
	}
	return next.persist(ctx, w.TX, raw)
}

// copyConfirmed 只从本单已经校验的只读值派生，不能由页面指定旧引用。
func (m EntryMaterials) copyConfirmed(ctx context.Context, tx *ent.Tx, f *materialForm, values map[string]string) error {
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name"} {
		if f.Content.Fields[key].Source != "SHARED" || values[key] == "" {
			return roles.ErrConflict
		}
		if err := m.sealEntryValue(ctx, tx, f, entryInput{key, values}); err != nil {
			return err
		}
	}
	for key, ref := range m.Write.Values {
		old := f.Content.Fields[key]
		f.Content.Fields[key] = FormValue{Source: "SELF", Edition: old.Edition + 1, Ref: ref}
	}
	return nil
}

// priorValues 按原单用途读取待本人重认的共用值。
func (r *selfValueRead) priorValues(keys []string) error {
	reader := selfSharedRead{entry: r.entry, ctx: r.ctx, tx: r.tx, store: r.store}
	for _, key := range keys {
		v, err := reader.priorValue(key)
		if err != nil {
			return err
		}
		r.out[key] = v
	}
	return nil
}

// requireRetake 合并照片基线，不丢失原退回原因和其他可补交项。
func (f *EntryForm) requireRetake(changed map[string]int64) {
	c := &f.Content
	for _, key := range []string{"identity.photo", "bank.photo"} {
		r := c.Returns[key]
		r.ReadOnly, r.Edition = false, c.Fields[key].Edition
		c.Returns[key], changed[key] = r, 0
		if !slices.Contains(f.Allowed, key) {
			f.Allowed = append(f.Allowed, key)
		}
	}
}

// retireOriginals 一次撤用证件全部分面和整卡。各槽历史版次仍从归单记录读取。
func (c *FormContent) retireOriginals(ctx context.Context, tx *ent.Tx, tenant int64) error {
	if err := c.withdrawPhotos(ctx, tx, UploadPlan{Tenant: tenant, Category: "ID_BOTH"}); err != nil {
		return err
	}
	if err := c.withdrawPhotos(ctx, tx, UploadPlan{Tenant: tenant, Category: "BANK_CARD"}); err != nil {
		return err
	}
	// 保留证件类型与逐项重拍基线，清空原件和识别引用，禁止新旧分面混用。
	c.Originals.Files, c.Originals.Confirmed = nil, false
	c.Card = per.Original{}
	c.retarget(0, per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder)
	return nil
}

// resumingShared 判定原有转独立副本计划是否已被当前在职范围取代。
func (f EntryForm) resumingShared() bool {
	return f.Mode == "SELF" && f.shared && f.Content.Retake
}

// adoptCurrent 换版才新增用途，恢复时同版也必须重新核对全部在用资料。
func (k sharedIssue) adoptCurrent(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile) error {
	if len(k.changed) > 0 {
		if err := k.authorize(ctx, tx, rows); err != nil {
			return err
		}
	}
	if !k.form.resumingShared() {
		return nil
	}
	if err := k.checkResumedUses(ctx, tx, rows); err != nil {
		return err
	}
	k.form.Content.resumeShared(k.changed)
	return nil
}

// checkResumedUses 恢复后的四类现值必须整组有效，沿用未变化项原有的本单用途。
func (k sharedIssue) checkResumedUses(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile) error {
	current, err := k.form.Content.selectedProfiles(rows)
	if err != nil {
		return err
	}
	selected := make(map[int64]*ent.HcmPerProfile, len(current))
	for _, row := range current {
		selected[*row.SecretID] = row
	}
	if k.doc.PersonID == nil || len(selected) != len(current) {
		return roles.ErrConflict
	}
	return k.activeUses(ctx, tx, selected)
}

// resumeShared 以当前共用版重建只读确认，保留人工退补和与截止无关的材料。
func (c *FormContent) resumeShared(changed map[string]int64) {
	if c.Returns == nil {
		c.Returns = map[string]FormReturn{}
	}
	for key, v := range c.Fields {
		if sharedField(key) && v.Source == "SHARED" {
			r := c.Returns[key]
			r.ReadOnly, r.Edition, r.Recollect = true, v.Edition, false
			c.Returns[key], changed[key] = r, v.Ref
		}
	}
	// 已撤用的照片不能复活，缺件仍可在本单补交。
	for _, key := range []string{"identity.photo", "bank.photo"} {
		if c.RetakePhoto(key) {
			r := c.Returns[key]
			r.Recollect = true
			c.Returns[key] = r
		}
	}
	c.Retake = false
	c.finishSharedPhotos()
}

// finishSharedPhotos 只移除系统点名且已按本单拍齐的项，分面证件必须双面齐全。
func (c *FormContent) finishSharedPhotos() {
	for _, key := range []string{"identity.photo", "bank.photo"} {
		r := c.Returns[key]
		if !r.Recollect || r.Reason != 0 || len(r.More) > 0 || c.Fields[key].Edition <= r.Edition {
			continue
		}
		if key == "identity.photo" && c.Originals.Valid("APPROVAL") || key == "bank.photo" && c.Card.ID > 0 {
			delete(c.Returns, key)
		}
	}
}

// 末份工作截止后只重采本次入职所需的值与照片，原工作历史不得被改写。
package data

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// recollects 系统重采只限共用值、证件照片和银行卡照片，不替代普通退回原因。
func (r FormReturn) recollects(key string) bool {
	return r.Recollect && !r.ReadOnly && (sharedField(key) || key == "identity.photo" || key == "bank.photo")
}

// requiresRecollection 本人重拍和经办重采都只能重新开放已点名的本单字段。
func (c FormContent) requiresRecollection(key string) bool {
	return c.RetakePhoto(key) || c.Returns[key].recollects(key)
}

// endShared 未送审的现值失效后按同一资料计划调整原单，已冻结的单据须先撤回或退回。
func (k reviewDocket) endShared(ctx context.Context, tx *ent.Tx, f *EntryForm, at time.Time) error {
	plan := perstore.EntryProfile{Stage: f.Stage, WasShared: f.Content.wasShared()}.Reconcile()
	if !plan.RevokeSession || plan.Stage != "FILL" && plan.Stage != "SUPPLEMENT" {
		return nil
	}
	if err := k.refreshAccess(ctx, tx, true); err != nil {
		return err
	}
	// 仅清当前引用。旧版次仍用于拒绝借用上一次提交和已核原件。
	f.Stage = plan.Stage
	changed := f.recollectFields()
	return k.refreshShared(ctx, tx, f, EntryReviewCommand{Target: f.Target, OwnerEpoch: k.row.OwnerEpoch, At: at, Values: changed})
}

// wasShared 以当版表单的共用来源识别上次核准范围，重采后不再触发第二次。
func (c FormContent) wasShared() bool {
	for key, v := range c.Fields {
		if sharedField(key) && v.Source == "SHARED" {
			return true
		}
	}
	return false
}

// recollectFields 重开所有受影响项，保留其他已退回材料和审批以外的原始版次。
func (f *EntryForm) recollectFields() map[string]int64 {
	c := &f.Content
	c.Truth, c.Phone, c.Comparisons = 0, nil, nil
	if c.Returns == nil {
		c.Returns = map[string]FormReturn{}
	}
	// 旧件只保留槽位版次用于重拍，不能作为本次证据。
	c.resetPhotos()
	changed := map[string]int64{}
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number", "identity.photo", "bank.photo"} {
		v := c.Fields[key]
		changed[key] = v.Ref
		c.Fields[key] = FormValue{Edition: v.Edition}
		c.Returns[key] = FormReturn{Edition: v.Edition, Recollect: true}
		// 原有补交项不可重复加入可写清单。
		if !slices.Contains(f.Allowed, key) {
			f.Allowed = append(f.Allowed, key)
		}
	}
	return changed
}

// refreshAccess 重新定位本单已核账号，换版收回旧入口；全局登录代次仍归离职或恢复操作管理。
func (k *reviewDocket) refreshAccess(ctx context.Context, tx *ent.Tx, dedicated bool) error {
	d := k.row
	row, err := tx.HcmPerEntryAccess.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.CaseID(d.CaseID),
		e.StateIn("READ_ONLY", "WRITABLE", "PENDING")).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	k.self = entryWriter(row)
	if row.Dedicated == dedicated {
		return nil
	}
	return tx.HcmPerEntryAccess.UpdateOne(row).SetDedicated(dedicated).AddVersion(1).Exec(ctx)
}

// resetPhotos 逐槽保留下一版归单需要的序号，旧件不可参与新证件或整卡核验。
func (c *FormContent) resetPhotos() {
	c.Card = per.Original{Edition: c.Card.Edition, Category: c.Card.Category}
	c.Cards = nil
	for i, v := range c.Originals.Files {
		c.Originals.Files[i] = per.Original{Edition: v.Edition, Category: v.Category}
	}
}

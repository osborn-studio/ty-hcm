// 共用资料的历史确认、现值差异、补交和异议全部从主库锁内装配。
package data

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryMaterials 检查本企业受控用途可用，具体期限和授权仍在业务锁内重查。
func (r SecretRepo) EntryMaterials(tenant int64, items ...string) error {
	if r.DB == nil || r.Keys == nil || r.Keys.tenant != tenant || r.Uses.Clock == nil || r.Uses.Scopes == nil {
		return errSecretFault
	}
	r.Keys.mu.RLock()
	defer r.Keys.mu.RUnlock()
	for _, item := range items {
		if r.Keys.active[item] <= 0 || item == "TEMP" && r.Jobs.WithParts == nil {
			return errSecretFault
		}
	}
	return nil
}

// EntryProfileMaterials 复用锁内解封口核对本单现值，不接收页面提供的差异结论。
type EntryProfileMaterials struct {
	Store SecretRepo // 企业密钥、用途、保留期与混件判定
}

// Read 只填充本次原单的资料事实，恢复意图由第 8 批在锁内传入。
func (m EntryProfileMaterials) Read(ctx context.Context, tx *ent.Tx, k *EntryProfileCheck) error {
	if tx == nil || k == nil || m.Store.Keys == nil || m.Store.Uses.Clock == nil || m.Store.Uses.Scopes == nil || k.Operator.At.IsZero() {
		return errSecretFault
	}
	// 先锁本单并还原上次确认，不能用页面旧值代替。
	loaded, err := m.form(ctx, tx, k)
	if err != nil {
		return err
	}
	k.Profile.Stage = loaded.row.Stage
	if err = m.lastConfirmation(ctx, tx, k, loaded.row.CaseID); err != nil {
		return err
	}
	// 截止后已在本单建立重拍基线，不再重复提升代次。
	if loaded.form.Content.Retake {
		k.Profile.WasShared = false
	}
	if err = m.differences(ctx, tx, k, loaded); err != nil {
		return err
	}
	m.returns(k, loaded.form)
	m.photos(k, loaded.row)
	return m.dispute(ctx, tx, k, loaded.row)
}

// profileForm 一次锁内读取的原单及其受控表单。
type profileForm struct {
	row  *ent.HcmPerDocket // 已锁原单
	form EntryForm         // 当版受控引用
}

// form 重新锁当前原单，企业、修订和人员根必须一致。
func (m EntryProfileMaterials) form(ctx context.Context, tx *ent.Tx, k *EntryProfileCheck) (profileForm, error) {
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(k.Operator.Actor.TenantID)), d.BookID(k.Operator.Actor.BookID),
		d.RevisionID(k.Revision), d.Kind("ENTRY")).ForUpdate().Only(ctx)
	if err != nil {
		return profileForm{}, err
	}
	if row.PersonID != nil && *row.PersonID != k.Root {
		return profileForm{}, roles.ErrConflict
	}
	form, err := decodeForm(row)
	return profileForm{row: row, form: form}, err
}

// lastConfirmation 上次本人确认时的共享范围由本单入口的 Dedicated 快照还原。
func (m EntryProfileMaterials) lastConfirmation(ctx context.Context, tx *ent.Tx, k *EntryProfileCheck, caseID int64) error {
	row, err := tx.HcmPerEntryAccess.Query().Where(access.TenantID(int64(k.Operator.Actor.TenantID)), access.BookID(k.Operator.Actor.BookID),
		access.CaseID(caseID), access.StateIn("PENDING", "WRITABLE", "READ_ONLY")).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	k.Profile.WasShared = !row.Dedicated
	return nil
}

// differences 在职共用值比较资料版，非共用值通过共用口确认仍可合法读取。
func (m EntryProfileMaterials) differences(ctx context.Context, tx *ent.Tx, k *EntryProfileCheck, loaded profileForm) error {
	if k.Profile.Shared {
		return m.shared(ctx, tx, k, loaded.form)
	}
	m.missingValues(k, loaded.form)
	keys := []string{"name", "phone", "identity.number", "bank.name"}
	allowed := m.readableValues(k, loaded.form, keys)
	if len(allowed) == 0 {
		return nil
	}
	q := EntryUnsealQuery{Docket: loaded.row, Form: loaded.form, Fields: allowed, Allowed: allowed}
	_, err := EntryUnseal(m).Read(ctx, tx, q)
	return err
}

// readableValues 缺引用的项不再解封，其余字段仍须逐项核用途。
func (m EntryProfileMaterials) readableValues(k *EntryProfileCheck, form EntryForm, keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if form.Content.Fields[key].Ref > 0 && (!form.Content.Retake || form.Content.Fields[key].Source != "SHARED") {
			out = append(out, key)
		}
	}
	return out
}

// missingValues 姓名、手机、证件和整卡缺当前引用时逐项记缺件。
func (m EntryProfileMaterials) missingValues(k *EntryProfileCheck, form EntryForm) {
	for key, bit := range map[string]perstore.ProfileItems{"name": perstore.NameValue, "phone": perstore.PhoneValue,
		"identity.number": perstore.IDValue, "bank.name": perstore.CardValue} {
		if form.Content.Fields[key].Ref <= 0 {
			k.Profile.Missing |= bit
		}
	}
}

// shared 现行四类资料逐版比较，缺现值与确认后变化分别记录。
func (m EntryProfileMaterials) shared(ctx context.Context, tx *ent.Tx, k *EntryProfileCheck, form EntryForm) error {
	rows, err := tx.HcmPerProfile.Query().Where(p.TenantID(int64(k.Operator.Actor.TenantID)), p.PersonID(k.Root),
		p.ActiveFromLTE(k.Operator.At), p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(k.Operator.At))).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	current := make(map[string]*ent.HcmPerProfile, len(rows))
	for _, row := range rows {
		if current[row.FieldCode] != nil {
			return roles.ErrConflict
		}
		current[row.FieldCode] = row
	}
	return m.compareShared(k, form, current)
}

// compareShared 逐类核对当前引用、版号和 SHARED 来源，不把旧确认当现值。
func (m EntryProfileMaterials) compareShared(k *EntryProfileCheck, form EntryForm, current map[string]*ent.HcmPerProfile) error {
	for field, bit := range map[string]perstore.ProfileItems{"NAME": perstore.NameValue, "PHONE": perstore.PhoneValue, "ID": perstore.IDValue, "CARD": perstore.CardValue} {
		row := current[field]
		if row == nil || row.SecretID == nil || *row.SecretID <= 0 {
			k.Profile.Missing |= bit
			continue
		}
		for _, key := range sharedKeys(field) {
			m.compareSharedField(k, form.Content.Fields[key], *row, bit)
		}
	}
	return nil
}

// compareSharedField 同一字段的引用、资料版与来源必须同时符合现值。
func (m EntryProfileMaterials) compareSharedField(k *EntryProfileCheck, value FormValue, row ent.HcmPerProfile, bit perstore.ProfileItems) {
	switch {
	case value.Ref <= 0:
		k.Profile.Missing |= bit
	case value.Ref != *row.SecretID || value.Edition != row.Edition || value.Source != "SHARED":
		k.Profile.Changed |= bit
	}
}

// returns 尚未换版或只读未重认的项目继续保留在原补交集合。
func (m EntryProfileMaterials) returns(k *EntryProfileCheck, form EntryForm) {
	for key, item := range form.Content.Returns {
		if item.ReadOnly || form.Content.requiresRecollection(key) || form.Content.Fields[key].Edition <= item.Edition {
			k.Profile.PreviousRequired |= entryProfileBit(key)
		}
	}
}

// photos 本单七项照片依据缺任一项即记对应照片缺件，不用上传记录代替。
func (m EntryProfileMaterials) photos(k *EntryProfileCheck, row *ent.HcmPerDocket) {
	day := row.EffectiveOn.Format(time.DateOnly)
	for _, field := range []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry} {
		if _, err := CurrentPhoto(row, field, day, "MANUAL"); err != nil {
			k.Profile.Missing |= perstore.IDPhoto
			break
		}
	}
	for _, field := range []per.PhotoField{per.CardBank, per.CardNumber, per.CardHolder} {
		if _, err := CurrentPhoto(row, field, day, "MANUAL"); err != nil {
			k.Profile.Missing |= perstore.CardPhoto
			break
		}
	}
}

// dispute 只有本版仍有效的本人异议及后续核实状态阻止送审。
func (m EntryProfileMaterials) dispute(ctx context.Context, tx *ent.Tx, k *EntryProfileCheck, row *ent.HcmPerDocket) error {
	if row.FillMode == "SELF" {
		v, err := SharedDispute(ctx, tx, row)
		k.Profile.Disputed = v.State == "CHECK"
		return err
	}
	record, err := perstore.ProxyStatus(ctx, tx, row)
	if errors.Is(err, flow.ErrConflict) {
		return nil
	}
	if err != nil {
		return err
	}
	k.Profile.Disputed = record.Response == "DISPUTED" || record.Response == "UPHELD" || record.Response == "CORRECTED"
	return nil
}

// entryProfileBit 将受控表单字段映射到共用资料位，未知项不扩张。
func entryProfileBit(key string) perstore.ProfileItems {
	// 单值项与照片项分别映射，未知字段没有资料位。
	switch key {
	case "name":
		return perstore.NameValue
	case "phone":
		return perstore.PhoneValue
	// 证件整组共用一个资料位。
	case "identity.kind", "identity.number", "identity.expiry":
		return perstore.IDValue
	case "bank.name", "bank.number", "bank.holder":
		return perstore.CardValue
	// 两类照片只影响本单补件。
	case "identity.photo":
		return perstore.IDPhoto
	case "bank.photo":
		return perstore.CardPhoto
	default:
		return 0
	}
}

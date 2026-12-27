// 新用途独立密封，旧单的清除期限和查验结果不变。一次批量写入值、原件及保留行。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
	"time"
)

// Offer 按本次受理另封安排。确已报到时日期必须使用已经复核的实际日。
func (m *ReissueMaterials) Offer(v EntryIssue) SealEntry {
	return func(ctx context.Context, tx *ent.Tx, id int64) (EntryRefs, error) {
		use, err := v.Registration.IssueUse(ctx, tx, id)
		if err != nil {
			return EntryRefs{}, err
		}
		raw, err := m.offerBody(v.Start)
		defer clear(raw)
		if err != nil {
			return EntryRefs{}, err
		}
		ref, err := m.Store.Write(ctx, tx, SecretWrite{Use: use, Item: "OFFER", Plain: raw})
		return EntryRefs{Offer: ref.ID}, err
	}
}

// offerBody 日期未变时只重封，已报到且日期改变时另核新安排。
func (m *ReissueMaterials) offerBody(day string) ([]byte, error) {
	raw, err := m.Store.Keys.verify(m.secrets[m.original.Offer])
	if err != nil || day == m.Doc.EffectiveOn.Format(time.DateOnly) {
		return raw, err
	}
	defer clear(raw)
	return actualOffer(raw, day)
}

// actualOffer 按旧密文核对试用日期等依赖，无效的安排不能直接沿用。
func actualOffer(raw []byte, day string) ([]byte, error) {
	var offer per.EntryOffer
	if json.Unmarshal(raw, &offer) != nil {
		return nil, roles.ErrConflict
	}
	offer.Start = day
	if _, err := normalizedOffer(offer); err != nil {
		return nil, err
	}
	return json.Marshal(offer)
}

// reissuePart 单个值或原件的新用途，银行整卡只写一次。
type reissuePart struct {
	key    string            // 字段
	source *ent.HcmPerSecret // 已核旧版
	file   *ent.HcmPerAsset  // 已核原件
	scope  string            // 新单独立事项
}

// Copy 按所选清单创建副本，不照搬旧办理稿、代理签名和核验结果。
func (m *ReissueMaterials) Copy(ctx context.Context, tx *ent.Tx, f *FormContent) error {
	parts, err := m.parts(f)
	if err != nil || len(parts) == 0 {
		return err
	}
	if err = m.fence(ctx, tx, parts); err != nil {
		return err
	}
	// 全部密文均准备好才落库，避免逐件回查。
	rows := make([]*ent.HcmPerSecretCreate, 0, len(parts))
	for _, part := range parts {
		row, err := m.sealPart(tx, part)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	saved, err := tx.HcmPerSecret.CreateBulk(rows...).Save(ctx)
	if err != nil {
		return err
	}
	return (copyBatch{m, f, parts, saved}).retain(ctx, tx)
}

// parts 新共用值只读，核对仍指向现值的有效用途，非共用资料重建独立副本。
func (m *ReissueMaterials) parts(f *FormContent) ([]reissuePart, error) {
	var items []reissuePart
	for _, key := range slices.Sorted(maps.Keys(f.Fields)) {
		v := f.Fields[key]
		if v.Ref <= 0 || v.Ref != m.Values[key].Ref || v.Edition != m.Values[key].Edition {
			return nil, roles.ErrConflict
		}
		if key == "bank.number" {
			continue
		}
		// 共用值保留现值行，原单值只采用独立副本。
		if key == "identity.photo" || key == "bank.photo" {
			items = append(items, m.photoParts(key)...)
		} else if v.Source == "SHARED" {
			m.comparison(f, key, reference(m.secrets[v.Ref]), m.uses[v.Ref].ScopeKey)
		} else {
			items = append(items, reissuePart{key, m.secrets[v.Ref], nil, entryUse(m.Target, m.Command, key).Scope})
		}
	}
	return items, nil
}

// photoParts 每张图均有独立的密文和用途，保持原正反面方向和顺序。
func (m *ReissueMaterials) photoParts(key string) []reissuePart {
	files := m.original.Originals.Files
	if key == "bank.photo" {
		files = []per.Original{m.original.Card}
	}
	var parts []reissuePart
	for _, file := range files {
		asset := m.assets[file.ID]
		scope := entryUse(m.Target, m.Command, fmt.Sprintf("%s/%s/%d", key, file.Category, asset.Seq)).Scope
		parts = append(parts, reissuePart{key, m.secrets[file.Secret], asset, scope})
	}
	return parts
}

// fence 多个用途共取一把退役锁，一次查询检查是否出现更高的写入密钥版本。
func (m *ReissueMaterials) fence(ctx context.Context, tx *ent.Tx, parts []reissuePart) error {
	tenant, k := m.Target.TenantID, m.Store.Keys
	if err := keyFence(ctx, tx, tenant, false); err != nil {
		return err
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	var newer []predicate.HcmPerSecret
	// 用途版本在同一把锁内核对。
	for _, part := range parts {
		item := part.source.Item
		if k.tenant != tenant || k.active[item] <= 0 {
			return errSecretFault
		}
		newer = append(newer, s.And(s.Item(item), s.KeyVersionGT(k.active[item])))
	}
	found, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.Or(newer...)).Exist(ctx)
	if err != nil || found {
		return errSecretFault
	}
	return nil
}

// sealPart 使用独立编号和现行密钥，证件标记用同次核实的种类重新生成。
func (m *ReissueMaterials) sealPart(tx *ent.Tx, p reissuePart) (*ent.HcmPerSecretCreate, error) {
	k, d := m.Store.Keys, m.Target
	plain, err := k.verify(p.source)
	defer clear(plain)
	if err != nil {
		return nil, err
	}
	// 采用当前企业用途密钥重新密封。
	v, err := k.seal(envelope.SecretRef{Tenant: d.TenantID, UID: rand.Text(), Item: p.source.Item}, plain)
	if err != nil {
		return nil, err
	}
	b := tx.HcmPerSecret.Create().SetTenantID(d.TenantID).SetUID(v.ref.UID).SetItem(v.ref.Item).SetCipher(v.body).SetDigest(sumText(v.body)).
		SetCommandID(m.Command).SetKeyVersion(v.ref.Version).SetCaseID(d.CaseID)
	if v.ref.Item == "ID" {
		marker, err := m.marker(plain)
		if err != nil {
			return nil, err
		}
		b.SetMarker(marker)
	}
	return b, nil
}

// marker 身份证类型与号码必须成对，不能用缺少来源的字段推定。
func (m *ReissueMaterials) marker(number []byte) (string, error) {
	source := m.secrets[m.Values["identity.kind"].Ref]
	if source == nil || source.Item != "PROFILE" {
		return "", errSecret
	}
	kind, err := m.Store.Keys.verify(source)
	defer clear(kind)
	if err != nil {
		return "", err
	}
	return m.Store.Keys.DocumentMarker(string(kind), number)
}

// copyBatch 创建的新原件与使用权均按已核顺序回填。
type copyBatch struct {
	*ReissueMaterials                     // 当前新单
	form              *FormContent        // 不含旧办理结果
	parts             []reissuePart       // 资料清单
	rows              []*ent.HcmPerSecret // 新密文行
}

// retain 新用途按新单计期，旧期限不作修改。
func (b copyBatch) retain(ctx context.Context, tx *ent.Tx) error {
	d := b.Target
	var uses []*ent.HcmPerRetentionCreate
	var assets []*ent.HcmPerAssetCreate
	for i, p := range b.parts {
		ref := reference(b.rows[i])
		uses = append(uses, tx.HcmPerRetention.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetCompanyKey(d.CompanyKey).
			SetSubjectKey(d.SubjectKey).SetSecretID(ref.ID).SetScopeKey(p.scope).SetState("OPEN").SetFromAt(time.Now().UTC()))
		// 文件另建原件，普通字段直接关联新值。
		if a := p.file; a != nil {
			assets = append(assets, tx.HcmPerAsset.Create().SetTenantID(d.TenantID).SetSecretID(ref.ID).SetCategory(a.Category).SetSeq(a.Seq).
				SetEdition(1).SetFieldSet(a.FieldSet).SetFirstAt(a.FirstAt).SetSizeBytes(a.SizeBytes))
		} else {
			b.field(p, ref)
		}
	}
	return b.persist(ctx, tx, uses, assets)
}

// persist 所有密文都有新单用途后才能挂接照片。
func (b copyBatch) persist(ctx context.Context, tx *ent.Tx, uses []*ent.HcmPerRetentionCreate, assets []*ent.HcmPerAssetCreate) error {
	if err := tx.HcmPerRetention.CreateBulk(uses...).Exec(ctx); err != nil || len(assets) == 0 {
		return err
	}
	saved, err := tx.HcmPerAsset.CreateBulk(assets...).Save(ctx)
	if err != nil {
		return err
	}
	return b.attach(saved)
}

// field 由新值重建新一轮核验依据，整卡的两个键始终使用同一个版本。
func (b copyBatch) field(p reissuePart, ref SecretRef) {
	v := FormValue{Ref: ref.ID, Edition: 1, Source: "COPY"}
	b.form.Fields[p.key] = v
	if p.key == "bank.name" {
		b.form.Fields["bank.number"] = v
	}
	b.comparison(b.form, p.key, ref, p.scope)
}

// comparison 只准备新作业必需的录入值，不复制原识别结果和签名。
func (m *ReissueMaterials) comparison(f *FormContent, k string, ref SecretRef, scope string) {
	values := EntryMaterials{Write: SelfWrite{Values: map[string]int64{}}}
	values.remember(f, k, ref.Freeze(), scope)
}

// attach 新版识别定位只取新原件。双面同件为文件布局，不是本人真实性签名。
func (b copyBatch) attach(files []*ent.HcmPerAsset) error {
	b.form.Originals.Document, b.form.Originals.Other = b.original.Originals.Document, b.original.Originals.Other
	for i, p := range b.parts {
		if p.file == nil {
			continue
		}
		if len(files) == 0 || files[0].SecretID != b.rows[i].ID {
			return roles.ErrConflict
		}
		// 按新件的代次重建比较项。
		a := files[0]
		files = files[1:]
		file := per.Original{ID: a.ID, Secret: a.SecretID, UID: b.rows[i].UID, Edition: a.Edition, Category: a.Category, Scope: p.scope}
		b.form.place(file, a.Seq)
		b.form.Fields[p.key] = FormValue{Ref: a.ID, Edition: 1, Source: "COPY"}
	}
	return nil
}

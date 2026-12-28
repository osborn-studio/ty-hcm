// 同一填报稿的首传、续传和合件都复核真实的本人入口与材料版次。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// UploadTarget 目标不含版本化文件名、明文或临时密钥。
func (m EntryMaterials) UploadTarget() string {
	return fmt.Sprintf("entry/%d/%d", m.Write.Target.Case, m.Write.Target.Revision)
}

// Upload 逐阶段复用 0020 的命令、时钟、分块密封和去重。
func (m EntryMaterials) Upload() UploadRepo {
	return (EntryUpload{store: m.Store, materials: &m}).uploader()
}

// uploadGuard 不允许填写人以附件入口改动未点名项或他人的证件。
func (m EntryMaterials) uploadGuard(ctx context.Context, tx *ent.Tx, p UploadPlan) error {
	s := m.Write.Session
	if p.Case != s.Case || p.Person != 0 || p.Binding != s.Binding || p.Principal != "" || p.Command != m.Command || p.Target != m.UploadTarget() {
		return roles.ErrForbidden
	}
	f, err := m.load(ctx, tx)
	if err != nil {
		return err
	}
	if f.NeedsRetake() || p.Actor != f.actor || !f.CanEdit(photoKey(p)) {
		return roles.ErrConflict
	}
	return f.verifyEdition(ctx, tx, p)
}

// photoKey 卡片、证件和两项材料只允许按自己的字段范围写入。
func photoKey(p UploadPlan) string {
	switch p.Category {
	case "BANK_CARD":
		return "bank.photo"
	case "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO":
		return "identity.photo"
	case per.CategoryEntryForm:
		return "registration"
	case per.CategoryOther:
		return "materials"
	}
	return ""
}

// nextAsset 按当前稳定槽位的下一版受理，多资料页只能按顺序增加。
func (c FormContent) nextAsset(p UploadPlan) bool {
	// 登记表和其他材料按独立单槽保存当前原件版本。
	if materialUpload(p.Category) {
		return p.Sequence == 1 && p.Edition == c.Pictures[pictureKey(p)].Edition+1
	}
	if p.Category == "BANK_CARD" {
		return p.Sequence == 1 && p.Edition == c.Card.Edition+1
	}
	o := c.Originals
	if o.Document == "" || !identitySlot(p, o) {
		return false
	}
	// 其他证件只允许继续按序归单或逐页换版。
	return nextIdentityAsset(o, p)
}

// nextIdentityAsset 身份证正反面分别计版，其他证件按资料页计版。
func nextIdentityAsset(o per.OriginalSet, p UploadPlan) bool {
	if o.Other {
		if p.Sequence > int32(len(o.Files)) {
			return int(p.Sequence) == len(o.Files)+1 && p.Edition == 1
		}
		return p.Sequence > 0 && p.Edition == o.Files[p.Sequence-1].Edition+1
	}
	for _, v := range o.Files {
		if v.Category == p.Category {
			return p.Edition == v.Edition+1
		}
	}
	return p.Edition == 1
}

// materialUpload 登记表和其他材料只占一个独立材料槽。
func materialUpload(category string) bool {
	return category == per.CategoryEntryForm || category == per.CategoryOther
}

// pictureKey 上传槽位按类别和序号定位当前原件。
func pictureKey(p UploadPlan) string {
	return fmt.Sprintf("%s/%d", p.Category, p.Sequence)
}

// identitySlot 居民身份证只允许约定的两面或明确同件。
func identitySlot(p UploadPlan, o per.OriginalSet) bool {
	if o.Other {
		return p.Category == "ID_INFO" && o.Document != "ID"
	}
	return o.Document == "ID" && p.Sequence == 1 && (p.Category == "ID_FRONT" || p.Category == "ID_BACK" || p.Category == "ID_BOTH")
}

// Attach 本人明确声明双面同件后才按合件归单，声明不能改变既有上传意图。
func (m EntryMaterials) Attach(ctx context.Context, p UploadPlan, declaration string) (UploadedAsset, error) {
	if m.Store.DB == nil || declaration != p.Category {
		return UploadedAsset{}, roles.ErrInvalid
	}
	d, err := m.docket(ctx, m.Store.DB)
	if err != nil {
		return UploadedAsset{}, err
	}
	use := entryUse(d, p.Command, fmt.Sprintf("%s/%s/%d", photoKey(p), p.Category, p.Sequence))
	// 预读仅用于构造独立用途，最终绑定须在 0020 合件事务复核原登记。
	return (EntryUpload{materials: &m, store: m.Store, plan: p, use: use}).adopt(ctx)
}

// place 锁内复核原单归属，旧版撤用、写回及审计必须一起提交。
func (u EntryUpload) place(ctx context.Context, tx *ent.Tx, x UploadedAsset) error {
	m, p := *u.materials, u.plan
	f, err := m.load(ctx, tx)
	if err != nil || f.row.SubjectKey != u.use.Subject || f.row.CompanyKey != u.use.Company {
		return roles.ErrConflict
	}
	if err = f.Content.withdrawPhotos(ctx, tx, p); err != nil {
		return err
	}
	f.Content.place(u.original(x), p.Sequence)
	m.Write.Values = map[string]int64{photoKey(p): x.ID}
	if err = m.persist(ctx, tx, f); err != nil {
		return err
	}
	return m.attachReceipt(ctx, tx, f, x)
}

// attachReceipt 只在归单事务内确认新版本与回执。
func (m EntryMaterials) attachReceipt(ctx context.Context, tx *ent.Tx, f *materialForm, x UploadedAsset) error {
	// 审计只引用本次已成功换版的原单。
	cmd, err := tx.HcmCommand.Get(ctx, m.Command)
	if err != nil {
		return err
	}
	f.row.Version++
	if err = entryAudit(ctx, tx, cmd, f.row); err != nil {
		return err
	}
	// 归单和重试定位必须在同一事务提交。
	return tx.HcmCommand.UpdateOneID(m.Command).SetResultRef(fmt.Sprintf("asset:%d:%d", x.ID, x.Edition)).Exec(ctx)
}

// previous 证件正反面各自计版，其他证件按序号定位。
func (c FormContent) previous(p UploadPlan) per.Original {
	if materialUpload(p.Category) {
		return c.Pictures[pictureKey(p)]
	}
	if p.Category == "BANK_CARD" {
		return c.Card
	}
	for i, v := range c.Originals.Files {
		if v.Category == p.Category && (!c.Originals.Other || i+1 == int(p.Sequence)) {
			return v
		}
	}
	return per.Original{}
}

// place 新图只改用到本件的逐项识别版本。
func (c *FormContent) place(v per.Original, sequence int32) {
	switch v.Category {
	case per.CategoryEntryForm, per.CategoryOther:
		if c.Pictures == nil {
			c.Pictures = make(map[string]per.Original)
		}
		// 材料只按当前版本保留，字段引用由归单写入。
		c.Pictures[fmt.Sprintf("%s/%d", v.Category, sequence)] = v
	case "BANK_CARD":
		c.Card = v
		c.retarget(v.ID, per.CardBank, per.CardNumber, per.CardHolder)
	case "ID_INFO":
		c.placeInfo(v, sequence)
	case "ID_BOTH":
		c.Originals.Files, c.Originals.Confirmed = []per.Original{v}, true
		c.retarget(v.ID, per.IDName, per.IDType, per.IDNumber, per.IDExpiry)
	default:
		c.side(v)
	}
}

// placeInfo 非居民证件资料页可多页，首份才用于识别。
func (c *FormContent) placeInfo(v per.Original, sequence int32) {
	if int(sequence) > len(c.Originals.Files) {
		c.Originals.Files = append(c.Originals.Files, v)
	} else {
		c.Originals.Files[sequence-1] = v
	}
	// 其余资料页不替代首页的比对位置。
	if sequence == 1 {
		c.retarget(v.ID, per.IDName, per.IDType, per.IDNumber, per.IDExpiry)
	}
}

// side 从双面合件切回单面时对未重新上传的另一面立即失效。
func (c *FormContent) side(v per.Original) {
	o := &c.Originals
	if o.Confirmed {
		o.Files, o.Confirmed = nil, false
		c.retarget(0, per.IDName, per.IDType, per.IDNumber, per.IDExpiry)
	}
	// 仅保留同一证件的另一面，不能纳入同槽旧件。
	files := []per.Original{v}
	for _, old := range o.Files {
		if old.Category != v.Category {
			files = append(files, old)
		}
	}
	o.Files = files
	if v.Category == "ID_FRONT" {
		c.retarget(v.ID, per.IDName, per.IDType, per.IDNumber)
	} else {
		c.retarget(v.ID, per.IDExpiry)
	}
}

// retarget 仅改照片依据，保留已经密封的原值和用途。
func (c *FormContent) retarget(id int64, fields ...per.PhotoField) {
	for _, field := range fields {
		old := c.Comparisons[field]
		old.Asset = id
		c.link(field, old)
	}
}

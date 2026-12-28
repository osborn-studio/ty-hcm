// 合件只在内存解密，核实全件后将正式用途、业务引用与临时封闭一并提交。
package data

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	part "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Adoption 业务调用方提供已获准的单人用途和同事务挂接，不允许空挂。
type Adoption struct {
	Use  SecretUse                                           // 正式归属与独立期限
	Bind func(context.Context, *ent.Tx, UploadedAsset) error // 按原单版本登记引用并写审计
}

// UploadedAsset 交给业务层的最小定位。
type UploadedAsset struct {
	ID       int64     // 原件编号
	Edition  int64     // 照片版本
	Category string    // 材料槽位
	Ref      SecretRef // 受控密文引用
}

// Attach 归单之前重新核实目标和当前版本。
func (r UploadRepo) Attach(ctx context.Context, p UploadPlan, a Adoption) (UploadedAsset, error) {
	if p.Category == "IMPORT" || a.Bind == nil || !p.belongs(a.Use) {
		return UploadedAsset{}, roles.ErrInvalid
	}
	return withPartArea(ctx, r.Store, p.Tenant, func(c context.Context) (UploadedAsset, error) { return r.attach(c, p, a) })
}

// attach 已持临时件互斥，归属回调沿用本次事务。
func (r UploadRepo) attach(ctx context.Context, p UploadPlan, a Adoption) (UploadedAsset, error) {
	tx, row, err := r.locked(ctx, p)
	if err != nil {
		return UploadedAsset{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	// 密文、原件和业务引用必须一起落库。
	asset, err := r.assemble(ctx, tx, p, attachment{row, a.Use})
	if err != nil {
		return UploadedAsset{}, err
	}
	if a.Bind(ctx, tx, asset) != nil || r.commitBefore(tx, row.Deadline) != nil {
		return UploadedAsset{}, roles.ErrConflict
	}
	return asset, nil
}

// belongs 归单来源必须可回溯到本次同账套指令。
func (p UploadPlan) belongs(u SecretUse) bool {
	return u.Tenant == p.Tenant && u.Book == p.Book && u.Command == p.Command && (u.Case > 0 || u.Person > 0)
}

// attachment 合件所依据的锁内记录。
type attachment struct {
	row *ent.HcmPerUpload // 原上传尝试
	use SecretUse         // 独立业务用途
}

// assemble 文件结构与摘要都正确后才建正式资料。
func (r UploadRepo) assemble(ctx context.Context, tx *ent.Tx, p UploadPlan, a attachment) (UploadedAsset, error) {
	body, err := r.join(ctx, tx, p)
	if err != nil {
		return UploadedAsset{}, err
	}
	defer clear(body)
	// 不使用原文件名，复用已有格式解码与签名验证。
	ext, err := per.CheckMaterial("material."+p.Extension, body)
	if err != nil {
		return UploadedAsset{}, roles.ErrInvalid
	}
	p.Extension = ext
	asset, err := a.store(ctx, tx, p, sourceBody{r.Store, body})
	if err != nil || a.finish(ctx, tx, asset.ID, p) != nil {
		return UploadedAsset{}, errSecret
	}
	return asset, nil
}

// sourceBody 受控仓储及只在本次事务使用的合件。
type sourceBody struct {
	repo SecretRepo // 新用途密钥
	body []byte     // 原始字节
}

// store 业务原件和单人工作簿一律新密封及分配独立身份。
func (a attachment) store(ctx context.Context, tx *ent.Tx, p UploadPlan, source sourceBody) (UploadedAsset, error) {
	ref, err := source.repo.Write(ctx, tx, SecretWrite{Use: a.use, Item: "ASSET", Plain: source.body})
	if err != nil {
		return UploadedAsset{}, err
	}
	p.Size = int64(len(source.body))
	return a.save(ctx, tx, p, assetData{ref, p.Extension})
}

// assetData 实际验真的格式和独立载体。
type assetData struct {
	ref SecretRef // 新密文编号
	ext string    // 已经解码的格式
}

// assetFieldSet 服务端按归单类别写定内容，锁内用同一规则核查，不读取客户端分类。
func assetFieldSet(category, extension string) map[string]string {
	fields := map[string]string{"category": category, "extension": extension}
	maps.Copy(fields, per.AttachmentFields(category))
	return fields
}

// save 不保留原文件名、照片内容或分块地址。
func (a attachment) save(ctx context.Context, tx *ent.Tx, p UploadPlan, d assetData) (UploadedAsset, error) {
	fields, err := json.Marshal(assetFieldSet(p.Category, d.ext))
	if err != nil {
		return UploadedAsset{}, errSecret
	}
	row, err := tx.HcmPerAsset.Create().SetTenantID(p.Tenant).SetSecretID(d.ref.ID).
		SetCategory(p.Category).SetSeq(p.Sequence).SetEdition(p.Edition).SetFieldSet(fields).
		SetFirstAt(a.row.FirstAt).SetSizeBytes(p.Size).Save(ctx)
	if err != nil {
		return UploadedAsset{}, errSecret
	}
	return UploadedAsset{row.ID, p.Edition, p.Category, d.ref}, nil
}

// finish 原件挂接和分块撤用必须完整成功。
func (a attachment) finish(ctx context.Context, tx *ent.Tx, id int64, p UploadPlan) error {
	n, err := tx.HcmPerUpload.Update().Where(up.ID(a.row.ID), up.Version(a.row.Version), up.State("RECEIVING")).
		SetAssetID(id).SetState("ATTACHED").AddVersion(1).Save(ctx)
	if err != nil || n != 1 {
		return roles.ErrConflict
	}
	// 一次关闭整份临时使用。
	n, err = tx.HcmPerPart.Update().Where(part.TenantID(p.Tenant), part.BookID(p.Book), part.UploadID(a.row.ID), part.State("READY")).
		SetState("CLOSED").AddVersion(1).Save(ctx)
	if err != nil || n != p.count() {
		return roles.ErrConflict
	}
	return nil
}

// count 由固定块长和全件声明算出块数。
func (p UploadPlan) count() int { return int((p.Size + perstore.ChunkSize - 1) / perstore.ChunkSize) }

// join 一次加载全部受控位置，再按连续序号验读。禁止循环查库。
func (r UploadRepo) join(ctx context.Context, tx *ent.Tx, p UploadPlan) ([]byte, error) {
	rows, err := partsOf(tx, p).Order(part.ByOrdinal()).ForUpdate().All(ctx)
	if err != nil || len(rows) != p.count() {
		return nil, roles.ErrConflict
	}
	return r.copyParts(rows, p)
}

// copyParts 整件核对通过前不允许提交。
func (r UploadRepo) copyParts(rows []*ent.HcmPerPart, p UploadPlan) ([]byte, error) {
	body := make([]byte, p.Size)
	// 逐块校验声明长度，写入固定界限。
	for i, row := range rows {
		if row.State != "READY" || row.Ordinal != int32(i+1) || p.partSize(row.Ordinal) != row.SizeBytes ||
			r.copyPart(body[i*perstore.ChunkSize:], row) != nil {
			clear(body)
			return nil, roles.ErrConflict
		}
	}
	// 缺块、错序、篡改和全件摘要错误均拒绝。
	if sumText(body) != p.Digest {
		clear(body)
		return nil, roles.ErrInvalid
	}
	return body, nil
}

// copyPart 只在受控范围内打开一个分块，转存后立即清除短期缓冲。
func (r UploadRepo) copyPart(dst []byte, row *ent.HcmPerPart) error {
	data, err := r.readPart(row)
	if err != nil {
		return err
	}
	copy(dst, data)
	clear(data)
	return nil
}

// commitBefore 最后安装提交检查，避免业务挂接或其他提交钩子跨越绝对期限。
func (r UploadRepo) commitBefore(tx *ent.Tx, deadline time.Time) error {
	r.limitCommit(tx, deadline)
	return tx.Commit()
}

// limitCommit 原批和逐人开户事务共用首传截止，提交仍由各自的事务所有者负责。
func (r UploadRepo) limitCommit(tx *ent.Tx, deadline time.Time) {
	tx.OnCommit(func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			// 到达截止点不再允许提交。
			if !r.clock().Before(deadline) {
				return roles.ErrConflict
			}
			return next.Commit(ctx, tx)
		})
	})
}

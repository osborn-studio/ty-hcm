// 预检清单引用真实平台文件，领取前再核对全量识别信息。
package directory

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// importStats 业务侧只接收总行数和错误行数。
type importStats struct {
	Version int    `json:"version"`
	Count   uint32 `json:"count"`
	Errors  uint32 `json:"errors"`
}

// link 由底座分配正式文件号，受控地址永远留在服务端。
func (x *importSession) link(b *ent.HcmPerBatch, m *perstore.MaterialObject, kind string, stats importStats) error {
	raw, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	f, err := x.Tx.File.Create().SetTenantID(x.Actor.TenantID).SetCreatedBy(x.Actor.UserID).SetProvider(file.ProviderLocal).
		SetFileGUID(m.Key).SetContentHash(m.Digest).SetSize(m.Size).SetExtension(m.Extension).Save(x.ctx)
	if err != nil {
		return err
	}
	// 文件取件期不能长于该批的预检期限。
	return x.Tx.HcmPerArtifact.Create().SetTenantID(b.TenantID).SetBookID(b.BookID).SetBatchID(b.ID).SetKind(kind).
		SetFileID(int64(f.ID)).SetFileVersion(m.Version).SetDigest(m.Digest).SetManifest(raw).SetState("READY").SetExpiresAt(b.ExpiresAt).Exec(x.ctx)
}

// artifact 仅定位当前批次可用的指定文件，歧义时拒绝。
func (x *importSession) artifact(b *ent.HcmPerBatch, kind string) (*ent.HcmPerArtifact, error) {
	a, err := x.Tx.HcmPerArtifact.Query().Where(hcmperartifact.TenantID(b.TenantID), hcmperartifact.BookID(b.BookID),
		hcmperartifact.BatchID(b.ID), hcmperartifact.Kind(kind), hcmperartifact.State("READY"), hcmperartifact.ExpiresAtGT(x.Now)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return a, err
}

// locate 核对所属账号、内容摘要、文件类型和存储提供方。
func (x *importSession) locate(a *ent.HcmPerArtifact) (perstore.MaterialObject, error) {
	var out perstore.MaterialObject
	f, err := x.Tx.File.Query().Where(file.ID(uint32(a.FileID)), file.TenantID(x.Actor.TenantID), file.CreatedBy(x.Actor.UserID),
		file.ContentHash(a.Digest), file.ProviderEQ(file.ProviderLocal), file.DeletedAtIsNil()).Only(x.ctx)
	if ent.IsNotFound(err) {
		return out, roles.ErrNotFound
	}
	if err != nil {
		// 私有库定位信息必须完整。
		return out, err
	}
	if f.FileGUID == nil || f.Size == nil || f.Extension == nil {
		return out, roles.ErrConflict
	}
	return perstore.MaterialObject{Key: *f.FileGUID, Size: *f.Size, Digest: a.Digest, Version: a.FileVersion, Extension: *f.Extension}, nil
}

// 真实下载须重新读取未移除的修订引用和底座文件。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	ref "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// selectMaterial 由已核准的原单限定文件查询范围。
func (e *entrySession) selectMaterial() (*api.PersonnelDraftReply, error) {
	out, err := e.readEntry(e.input.RevisionId, "DOWNLOAD")
	if err != nil {
		return nil, err
	}
	if out.State != "DRAFT" {
		return nil, roles.ErrConflict
	}
	return out, e.authorizedFile(out.RevisionId)
}

// authorizedFile 只接受受控材料引用，不将请求扩展名拼接到路径。
func (e *entrySession) authorizedFile(revision string) error {
	q := e.files.request
	id, err := per.PlatformID(q.FileId)
	if err != nil || fmt.Sprint(id) != q.FileId {
		return roles.ErrInvalid
	}
	// 请求的扩展名不得影响服务器落盘路径。
	rev, err := per.RecordID(revision)
	if err != nil {
		return roles.ErrConflict
	}
	return e.confirmFile(rev, id, q)
}

// confirmFile 回读受控记录验证原人及版本。
func (e *entrySession) confirmFile(rev int64, id uint32, q *api.PersonnelMaterial) error {
	r, err := e.materialRefs(rev).Where(ref.FileID(int64(id)), ref.FileVersion(q.FileVersion), ref.ContentDigest(q.Digest)).Only(e.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !e.sameFile(r) || r.SlotKey != "PER_"+q.Extension {
		return roles.ErrNotFound
	}
	return e.findMaterial(id, q)
}

// findMaterial 使用逻辑外键再次核实原件所属企业、状态和内容。
func (e *entrySession) findMaterial(id uint32, q *api.PersonnelMaterial) error {
	f, err := e.Tx.File.Query().Where(file.ID(id), file.TenantID(e.Actor.TenantID), file.DeletedAtIsNil(),
		file.ContentHash(q.Digest), file.Extension(q.Extension), file.ProviderEQ(file.ProviderLocal)).Only(e.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrNotFound
	}
	if err != nil {
		return err
	}
	// 元数据不完整的文件不允许被读取。
	if f.FileGUID == nil || f.Size == nil {
		return roles.ErrConflict
	}
	e.files.selected = perstore.MaterialObject{Key: *f.FileGUID, Size: *f.Size, Version: q.FileVersion, Digest: q.Digest, Extension: q.Extension}
	return nil
}

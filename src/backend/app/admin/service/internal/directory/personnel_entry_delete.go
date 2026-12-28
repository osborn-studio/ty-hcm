// 旧草稿作废先在受理事务中撤销原件引用，再清理该稿单独持有的文件。
package directory

import (
	"errors"
	"io/fs"
	"maps"
	"math"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	ref "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	art "go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// retireDraft 仅以服务器核准的原修订定位。原请求重传时重读已经解除的引用。
func (e *entrySession) retireDraft(id string) error {
	e.files.retired = nil
	rev, err := per.RecordID(id)
	if err != nil {
		return roles.ErrConflict
	}
	rows, err := e.Tx.HcmFileRef.Query().Where(ref.TenantID(e.access.q.Tenant), ref.BookID(e.Actor.BookID), ref.RevisionID(rev),
		ref.SlotKeyIn("PER_pdf", "PER_png", "PER_jpeg")).ForUpdate().All(e.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	// 同单覆盖关系须逐一匹配，避免旧链接指向另一份资料。
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if !e.sameFile(r) || r.FileID <= 0 || r.FileID > math.MaxUint32 {
			return roles.ErrConflict
		}
		ids = append(ids, r.FileID)
	}
	return e.detachDraft(rev, ids, rows)
}

// detachDraft 存在其他合法引用时只撤本稿链接，不能清除共用文件。
func (e *entrySession) detachDraft(rev int64, ids []int64, rows []*ent.HcmFileRef) error {
	// 原号回查只读已封闭的文件，不重复写入。
	if slices.ContainsFunc(rows, func(r *ent.HcmFileRef) bool { return r.RemovedAt == nil }) {
		err := e.Tx.HcmFileRef.Update().Where(ref.TenantID(e.access.q.Tenant), ref.BookID(e.Actor.BookID), ref.RevisionID(rev), ref.FileIDIn(ids...),
			ref.SlotKeyIn("PER_pdf", "PER_png", "PER_jpeg"), ref.RemovedAtIsNil()).SetRemovedAt(e.Now).SetUpdatedAt(e.Now).AddVersion(1).Exec(e.ctx)
		if err != nil {
			return err
		}
	}
	// 只处理文件编号仍由本稿独占的对象。
	own := make(map[uint32]*ent.HcmFileRef)
	for _, r := range rows {
		own[uint32(r.FileID)] = r
	}
	if err := e.excludeSharedFiles(ids, own); err != nil || len(own) == 0 {
		return err
	}
	return e.retireLocalFiles(own)
}

// excludeSharedFiles 批量排除仍有其他修订或导入使用的文件。
func (e *entrySession) excludeSharedFiles(ids []int64, own map[uint32]*ent.HcmFileRef) error {
	// 文件编号全平台唯一，其他引用只参与排除，不读取其内容。
	other, err := e.Tx.HcmFileRef.Query().Where(ref.FileIDIn(ids...), ref.RemovedAtIsNil()).Select(ref.FieldFileID).All(e.ctx)
	if err != nil {
		return err
	}
	for _, r := range other {
		delete(own, uint32(r.FileID))
	}
	// 导入材料的用途独立于草稿。
	used, err := e.Tx.HcmPerArtifact.Query().Where(art.FileIDIn(ids...)).Select(art.FieldFileID).All(e.ctx)
	if err != nil {
		return err
	}
	for _, r := range used {
		delete(own, uint32(r.FileID))
	}
	return nil
}

// retireLocalFiles 先核实私有库位置和文件元信息，再在同一事务封闭平台文件。
func (e *entrySession) retireLocalFiles(own map[uint32]*ent.HcmFileRef) error {
	ids := slices.Collect(maps.Keys(own))
	files, err := e.Tx.File.Query().Where(file.TenantID(e.Actor.TenantID), file.IDIn(ids...), file.ProviderEQ(file.ProviderLocal)).ForUpdate().All(e.ctx)
	if err != nil {
		return err
	}
	if len(files) != len(ids) {
		return roles.ErrConflict
	}
	// 只保存本次真正可删除的私有文件，回滚时不碰磁盘。
	for _, f := range files {
		if err = e.retireFile(f, own[f.ID]); err != nil {
			return err
		}
	}
	if !slices.ContainsFunc(files, func(f *ent.File) bool { return f.DeletedAt == nil }) {
		return nil
	}
	return e.Tx.File.Update().Where(file.TenantID(e.Actor.TenantID), file.IDIn(ids...), file.DeletedAtIsNil()).SetDeletedBy(e.Actor.UserID).SetDeletedAt(e.Now).Exec(e.ctx)
}

// retireFile 引用摘要、扩展名和平台创建者都必须与本稿相符。
func (e *entrySession) retireFile(f *ent.File, r *ent.HcmFileRef) error {
	if f.FileGUID == nil || f.Size == nil || valueOf(f.CreatedBy) != e.Actor.UserID || valueOf(f.ContentHash) != r.ContentDigest || "PER_"+valueOf(f.Extension) != r.SlotKey {
		return roles.ErrConflict
	}
	e.files.retired = append(e.files.retired, perstore.MaterialObject{Key: *f.FileGUID, Size: *f.Size, Digest: r.ContentDigest, Extension: *f.Extension, Version: r.FileVersion})
	return nil
}

// discardDraft 提交后再校验实际文件，已清除的重试按成功处理。
func (f *entryFiles) discardDraft() error {
	for _, m := range f.retired {
		if _, err := m.Bytes(); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		// 另一个重复请求可能已经删除同一对象。
		if err := m.Discard(); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

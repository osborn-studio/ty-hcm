// 原件逻辑引用、文件元信息和修订版本在同一业务事务内提交。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 文件和来源必须同处当前企业、账套。
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	ref "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// attachEntry 每次新增原件均通过相同的版本竞争推进草稿。
func (e *entrySession) attachEntry() (*api.PersonnelDraftReply, error) {
	out, err := e.editEntry("SAVE")
	if err != nil {
		return nil, err
	}
	return out, e.insertMaterial(out.RevisionId)
}

// insertMaterial 由平台分配文件编号，再与修订建立唯一绑定。
func (e *entrySession) insertMaterial(revisionID string) error {
	f := e.files.staged
	row, err := e.Tx.File.Create().SetTenantID(e.Actor.TenantID).SetCreatedBy(e.Actor.UserID).SetProvider(file.ProviderLocal).
		SetFileGUID(f.Key).SetContentHash(f.Digest).SetSize(f.Size).SetExtension(f.Extension).Save(e.ctx)
	if err != nil {
		return err
	}
	// revisionId 已按旧版本及原身份锁定。
	revision, err := per.RecordID(revisionID)
	if err != nil {
		return roles.ErrConflict
	}
	if err = e.bindFile(revision, int64(row.ID)); err != nil {
		return err
	}
	e.files.linked = true
	return nil
}

// fileBasis 由原始来源、原人绑定、当前修订和实际文件组成。
func (e *entrySession) fileBasis(rev, id int64, version, sum string) per.MaterialRef {
	return per.MaterialRef{Tenant: e.access.q.Tenant, Book: e.Actor.BookID, Revision: rev, Binding: e.owner.BindingID,
		File: id, FileVersion: version, Digest: sum, Source: e.input.SourceKey, SourceVersion: e.input.SourceVersion}
}

// bindFile 只存核验依据与受控扩展名，不保存客户端路径。
func (e *entrySession) bindFile(rev, id int64) error {
	f := e.files.staged
	auth := e.fileBasis(rev, id, f.Version, f.Digest)
	if !auth.Matches(auth) {
		return roles.ErrInvalid
	}
	raw, err := json.Marshal(auth)
	if err != nil {
		return err
	}
	return e.Tx.HcmFileRef.Create().SetTenantID(auth.Tenant).SetBookID(auth.Book).SetRevisionID(rev).SetFileID(id).
		SetFileVersion(f.Version).SetSlotKey("PER_" + f.Extension).SetContentDigest(f.Digest).SetCoverage(raw).Exec(e.ctx)
}

// materialRefs 只查当前原单入职材料，已移除的文件不能再次展示。
func (e *entrySession) materialRefs(rev int64) *ent.HcmFileRefQuery {
	return e.Tx.HcmFileRef.Query().Where(ref.TenantID(e.access.q.Tenant), ref.BookID(e.Actor.BookID), ref.RevisionID(rev),
		ref.SlotKeyIn("PER_pdf", "PER_png", "PER_jpeg"), ref.RemovedAtIsNil())
}

// listMaterials 按修订批量回读仍有效的授权引用。
func (e *entrySession) listMaterials(out *api.PersonnelDraftReply) error {
	rev, err := per.RecordID(out.RevisionId)
	if err != nil {
		return roles.ErrConflict
	}
	refs, err := e.materialRefs(rev).Order(ent.Asc(ref.FieldID)).All(e.ctx)
	if err != nil {
		return err
	}
	// 每份依据都必须能核对到原人及来源。
	for _, r := range refs {
		if !e.sameFile(r) {
			return roles.ErrConflict
		}
		out.Materials = append(out.Materials, &api.PersonnelMaterial{FileId: fmt.Sprint(r.FileID), FileVersion: r.FileVersion, Digest: r.ContentDigest, Extension: r.SlotKey[4:]})
	}
	// 仅已提交可核对的引用才算作补件。
	if len(out.Materials) > 0 {
		out.Missing = slices.DeleteFunc(out.Missing, func(s string) bool { return s == "material" })
	}
	return nil
}

// sameFile 全维度比对受控来源链，拒绝关联错修订或错人的文件。
func (e *entrySession) sameFile(r *ent.HcmFileRef) bool {
	var approved per.MaterialRef
	return json.Unmarshal(r.Coverage, &approved) == nil && approved.Matches(e.fileBasis(r.RevisionID, r.FileID, r.FileVersion, r.ContentDigest))
}

// 导出实物保存在受限文件库，数据库只登记不可替换的版本化引用。
package directory

import (
	"encoding/json"

	// 生成协议与受控持久实体。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportArtifactInput 汇总一项文件登记所需的受控参数。
type exportArtifactInput struct {
	batch    *ent.HcmPerBatch         // 原受理批次
	object   *perstore.MaterialObject // 已写入私有库的对象
	kind     string                   // ROSTER 或 MANIFEST
	state    string                   // READY 或 ISSUED
	archive  string                   // 正式签发的不可变归档引用
	manifest exportManifest           // 受控计数和摘要
}

// discard 仅清理由本次失败受理暂存、尚未提交的清单。
func (a *exportAcceptance) discard() {
	if a != nil && a.manifest != nil {
		personnelCleanup(a.manifest.Discard)
	}
}

// stageExportManifest 将原请求和 marks 写入非公开 JSON 对象。
func (x *rosterSession) stageExportManifest(a *exportAcceptance) error {
	raw, err := json.Marshal(exportEnvelope{Request: a.request, Marks: a.marks})
	if err != nil {
		return err
	}
	a.manifest, err = perstore.StageImport("json", raw)
	return err
}

// linkAcceptanceManifest 首批文件固定为 READY MANIFEST。
func (x *rosterSession) linkAcceptanceManifest(a *exportAcceptance, cmd *ent.HcmCommand, b *ent.HcmPerBatch) error {
	manifest := exportManifest{Version: 1, Count: uint32(len(a.marks)), Authorization: x.exportObject(a.binding),
		Dependencies: orgDigest(cmd.RequestDigest, a.scope)}
	in := exportArtifactInput{batch: b, object: a.manifest, kind: "MANIFEST", state: "READY", manifest: manifest}
	_, err := x.linkExportArtifact(in)
	return err
}

// linkExportArtifact 文件身份与批次用途在同一事务中登记。
func (x *rosterSession) linkExportArtifact(in exportArtifactInput) (*ent.HcmPerArtifact, error) {
	raw, err := json.Marshal(in.manifest)
	if err != nil {
		return nil, err
	}
	// 文件记录只取对象自身的键、摘要、大小和扩展名。
	m := in.object
	f, err := x.Tx.File.Create().SetTenantID(x.Actor.TenantID).SetCreatedBy(x.Actor.UserID).SetProvider(file.ProviderLocal).
		SetFileGUID(m.Key).SetContentHash(m.Digest).SetSize(m.Size).SetExtension(m.Extension).SetCreatedAt(x.Now).Save(x.ctx)
	if err != nil {
		return nil, err
	}
	return x.createExportArtifact(in, raw, f.ID)
}

// createExportArtifact 分别记录用途、版本、摘要和取件状态。
func (x *rosterSession) createExportArtifact(in exportArtifactInput, raw []byte, fileID uint32) (*ent.HcmPerArtifact, error) {
	m, b := in.object, in.batch
	create := x.Tx.HcmPerArtifact.Create().SetTenantID(b.TenantID).SetBookID(b.BookID).SetBatchID(b.ID).SetKind(in.kind).
		SetFileID(int64(fileID)).SetFileVersion(m.Version).SetDigest(m.Digest).SetManifest(raw).SetState(in.state).
		SetExpiresAt(b.ExpiresAt).SetCreatedAt(x.Now)
	if in.archive != "" {
		create.SetArchiveRef(in.archive)
	}
	return create.Save(x.ctx)
}

// exportArtifactStates 普通文件可领取，工资文件必须完成正式归档。
func exportArtifactStates(kind string) []string {
	if kind == "PAYROLL" {
		return []string{"ISSUED"}
	}
	return []string{"READY"}
}

// exportArtifact 只定位原批次中用途和状态均匹配的唯一文件。
func (x *rosterSession) exportArtifact(b *ent.HcmPerBatch, kind string, states []string) (*ent.HcmPerArtifact, error) {
	a, err := x.Tx.HcmPerArtifact.Query().Where(hcmperartifact.TenantID(b.TenantID), hcmperartifact.BookID(b.BookID),
		hcmperartifact.BatchID(b.ID), hcmperartifact.Kind(kind), hcmperartifact.StateIn(states...)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return a, err
}

// locateExport 核对文件版本、摘要、所有者及本地私有库提供方。
func (x *rosterSession) locateExport(a *ent.HcmPerArtifact) (perstore.MaterialObject, error) {
	var out perstore.MaterialObject
	f, err := x.Tx.File.Query().Where(file.ID(uint32(a.FileID)), file.TenantID(x.Actor.TenantID), file.CreatedBy(x.Actor.UserID),
		file.ContentHash(a.Digest), file.ProviderEQ(file.ProviderLocal), file.DeletedAtIsNil()).Only(x.ctx)
	if ent.IsNotFound(err) {
		return out, roles.ErrNotFound
	}
	// 文件记录存在但关键字段缺失属于受控冲突，不退回默认值。
	if err != nil || f.FileGUID == nil || f.Size == nil || f.Extension == nil {
		if err == nil {
			err = roles.ErrConflict
		}
		return out, err
	}
	return perstore.MaterialObject{Key: *f.FileGUID, Version: a.FileVersion, Digest: a.Digest, Size: *f.Size, Extension: *f.Extension}, nil
}

// decodeExportEnvelope 只接受结构完整且种类匹配的服务端原请求。
func decodeExportEnvelope(raw []byte) (*exportEnvelope, error) {
	var out exportEnvelope
	if json.Unmarshal(raw, &out) != nil {
		return nil, roles.ErrConflict
	}
	if out.Daily != nil {
		return decodeDaily(raw)
	}
	if !exportRequestValid(out.Request) {
		return nil, roles.ErrConflict
	}
	return &out, nil
}

// validateExportEnvelope 清单必须对应原命令、原种类及原请求摘要。
func validateExportEnvelope(e *exportEnvelope, request, kind, digest string) error {
	if e == nil || e.Request == nil || e.Request.RequestId != request || e.Request.Kind != kind {
		return roles.ErrConflict
	}
	if e.Daily != nil {
		if kind != "EXPORT" || e.Daily.Order.ID != request || orgDigest(e.Daily.Order) != digest {
			return roles.ErrConflict
		}
		return nil
	}
	if orgDigest(e.Request) != digest {
		return roles.ErrConflict
	}
	return nil
}

// exportArchiveRef 用原命令追踪号和成品版本形成受控签发凭证。
func exportArchiveRef(trace string, b *ent.HcmPerBatch, kind string, m *perstore.MaterialObject) string {
	return orgDigest("PER_EXPORT_ARCHIVE", trace, b.TenantID, b.BookID, b.ID, b.Digest, kind, m.Version, m.Digest)
}

// issueExportManifest 工资签发时清单与成品分别取得不可变归档凭证。
func (x *rosterSession) issueExportManifest(a *ent.HcmPerArtifact, trace string, b *ent.HcmPerBatch, m *perstore.MaterialObject) error {
	if a.State != "READY" || a.ArchiveRef != nil {
		return roles.ErrConflict
	}
	archive := exportArchiveRef(trace, b, a.Kind, m)
	return x.Tx.HcmPerArtifact.UpdateOneID(a.ID).Where(hcmperartifact.Version(a.Version)).SetVersion(a.Version + 1).
		SetState("ISSUED").SetArchiveRef(archive).Exec(x.ctx)
}

// exportOutputsAbsent 租约恢复前必须确认没有成品或切片副作用。
func (x *rosterSession) exportOutputsAbsent(b *ent.HcmPerBatch) (bool, error) {
	files, err := x.Tx.HcmPerArtifact.Query().Where(hcmperartifact.TenantID(b.TenantID), hcmperartifact.BookID(b.BookID),
		hcmperartifact.BatchID(b.ID), hcmperartifact.Kind("ROSTER")).Count(x.ctx)
	if err != nil || files != 0 {
		return false, err
	}
	slices, err := x.Tx.HcmPerSlice.Query().Where(hcmperslice.TenantID(b.TenantID), hcmperslice.BookID(b.BookID),
		hcmperslice.BatchID(b.ID)).Count(x.ctx)
	return slices == 0, err
}

// exportMarkCounts 以多重集合保留重复行摘要的计数。
func exportMarkCounts(marks []string) map[string]int {
	out := make(map[string]int, len(marks))
	for _, mark := range marks {
		out[mark]++
	}
	return out
}

// exportSameMarks 后台和工资下载要求原摘要完整集合相等。
func exportSameMarks(before, current []string) bool {
	left, right := exportMarkCounts(before), exportMarkCounts(current)
	if len(left) != len(right) {
		return false
	}
	for mark, count := range left {
		if right[mark] != count {
			return false
		}
	}
	return true
}

// exportContainsMarks 普通下载允许当前集合增加行，但不得减少原行。
func exportContainsMarks(before, current []string) bool {
	counts := exportMarkCounts(current)
	for mark, count := range exportMarkCounts(before) {
		if counts[mark] < count {
			return false
		}
	}
	return true
}

// exportRequestName 下载文件名只由服务端种类决定。
func exportRequestName(q *api.PersonnelExportRequest) string {
	if q.Kind == "PAYROLL" {
		return "工资名册.xlsx"
	}
	return "当前名册.xlsx"
}

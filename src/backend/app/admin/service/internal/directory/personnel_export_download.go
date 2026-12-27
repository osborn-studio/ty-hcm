// 下载只发放原签发对象，领取前重新核验当前完整授权和原行摘要。
package directory

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"time"

	// 生成协议与受控持久实体。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportDownloadTicket 在两次事务间只保存受控对象及原回执证据。
type exportDownloadTicket struct {
	query    *api.PersonnelExportDownloadRequest // 客户端出示的四项原凭证
	binding  int64                               // 原自然人绑定
	command  *ent.HcmCommand                     // 原受理命令
	batch    *ent.HcmPerBatch                    // 原导出批次
	manifest perstore.MaterialObject             // 私有清单定位
	roster   perstore.MaterialObject             // 私有成品定位
}

// exportDownloadValid 请求号和批次号必须规范，版本与摘要不得为空。
func exportDownloadValid(q *api.PersonnelExportDownloadRequest) bool {
	if q == nil || !validKey(q.RequestId) || q.Version == "" || q.Digest == "" {
		return false
	}
	id, err := strconv.ParseInt(q.BatchId, 10, 64)
	return err == nil && id > 0 && fmt.Sprint(id) == q.BatchId
}

// exportDownload 实物在锁外回读，第二次事务防止对象被替换。
func (s SelfAccess) exportDownload(ctx context.Context, q *api.PersonnelExportDownloadRequest) (*api.PersonnelImportFileReply, error) {
	ticket := &exportDownloadTicket{query: q}
	// 第一次事务只定位受控对象并核对四项凭证，不读取文件内容。
	_, err := rosterWork(ctx, s, false, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return nil, x.prepareDownload(s, ticket)
	})
	if err != nil {
		return nil, err
	}
	content, manifest, err := ticket.readObjects()
	if err != nil {
		return nil, err
	}
	return s.confirmExportDownload(ctx, ticket, content, manifest)
}

// confirmExportDownload 重读清单并在写事务内完成复核和领取审计。
func (s SelfAccess) confirmExportDownload(ctx context.Context, t *exportDownloadTicket, content, manifest []byte) (*api.PersonnelImportFileReply, error) {
	envelope, err := t.envelope(manifest)
	if err != nil {
		return nil, err
	}
	// 第二次事务在企业写锁内重新定位、复核截止和当前授权，再登记领取审计。
	_, err = rosterWork(ctx, s, true, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return nil, x.confirmDownload(s, t, envelope)
	})
	if err != nil {
		return nil, err
	}
	// 文件名只由服务端种类决定，内容为第一次校验通过的原件。
	return &api.PersonnelImportFileReply{Name: exportRequestName(envelope.Request), Version: t.roster.Version,
		Digest: t.roster.Digest, Content: content}, nil
}

// readObjects 两个对象都按数据库摘要和大小校验后读取。
func (t *exportDownloadTicket) readObjects() ([]byte, []byte, error) {
	manifest, err := t.manifest.Bytes()
	if err != nil {
		return nil, nil, err
	}
	content, err := t.roster.Bytes()
	return content, manifest, err
}

// envelope 私有清单必须仍对应原命令及原请求摘要。
func (t *exportDownloadTicket) envelope(raw []byte) (*exportEnvelope, error) {
	out, err := decodeExportEnvelope(raw)
	if err != nil {
		return nil, err
	}
	return out, validateExportEnvelope(out, t.command.RequestKey, t.batch.Kind, t.command.RequestDigest)
}

// prepareDownload 定位原命令、批次、清单和成品，第二次调用必须一致。
func (x *rosterSession) prepareDownload(s SelfAccess, t *exportDownloadTicket) error {
	binding, err := x.exportIdentity(s)
	if err != nil {
		return err
	}
	// 命令和批次都按当前身份、绑定重新定位，不信任客户端出示的批次号。
	cmd, err := x.findExport(t.query.RequestId, binding)
	if err != nil {
		return err
	}
	b, err := x.exportBatch(cmd, binding)
	if err != nil {
		return err
	}
	return x.prepareDownloadObjects(t, cmd, b, binding)
}

// prepareDownloadObjects 核对四项凭证后再定位受控文件。
func (x *rosterSession) prepareDownloadObjects(t *exportDownloadTicket, cmd *ent.HcmCommand, b *ent.HcmPerBatch, binding int64) error {
	q := t.query
	// 批次须已完成且未到取件截止，出示的批次号必须与原批次一致。
	if b.State != "COMPLETED" || fmt.Sprint(b.ID) != q.BatchId || !x.Now.Before(b.ExpiresAt) {
		return roles.ErrConflict
	}
	if err := x.loadDownloadArtifacts(t, b); err != nil {
		return err
	}
	if t.roster.Version != q.Version || t.roster.Digest != q.Digest {
		return roles.ErrConflict
	}
	return x.rememberDownload(t, cmd, b, binding)
}

// loadDownloadArtifacts 工资的两份文件均须 ISSUED 且归档凭证齐备。
func (x *rosterSession) loadDownloadArtifacts(t *exportDownloadTicket, b *ent.HcmPerBatch) error {
	states := exportArtifactStates(b.Kind)
	manifest, err := x.exportArtifact(b, "MANIFEST", states)
	if err != nil {
		return err
	}
	roster, err := x.exportArtifact(b, "ROSTER", states)
	if err != nil {
		return err
	}
	// 两份文件各自的取件截止都须仍然有效，任一到期即整体拒绝。
	if !exportArtifactsCurrent(manifest, roster, x.Now) {
		return roles.ErrConflict
	}
	return x.locateDownloadArtifacts(t, b, manifest, roster)
}

// exportArtifactsCurrent 两份文件的取件截止均已登记且均晚于当前时刻。
func exportArtifactsCurrent(manifest, roster *ent.HcmPerArtifact, now time.Time) bool {
	return manifest.ExpiresAt != nil && roster.ExpiresAt != nil && now.Before(*manifest.ExpiresAt) && now.Before(*roster.ExpiresAt)
}

// locateDownloadArtifacts 核对正式归档凭证和实际文件身份。
func (x *rosterSession) locateDownloadArtifacts(t *exportDownloadTicket, b *ent.HcmPerBatch, manifest, roster *ent.HcmPerArtifact) error {
	if b.Kind == "PAYROLL" && (manifest.ArchiveRef == nil || roster.ArchiveRef == nil) {
		return roles.ErrConflict
	}
	manifestObject, err := x.locateExport(manifest)
	if err != nil {
		return err
	}
	rosterObject, err := x.locateExport(roster)
	if err != nil {
		return err
	}
	// 第二次定位必须连清单也与首次读取完全一致。
	if t.command != nil && (t.manifest != manifestObject || t.roster != rosterObject) {
		return roles.ErrConflict
	}
	t.manifest, t.roster = manifestObject, rosterObject
	return nil
}

// rememberDownload 第二次事务不得接受不同的批次或实物版本。
func (x *rosterSession) rememberDownload(t *exportDownloadTicket, cmd *ent.HcmCommand, b *ent.HcmPerBatch, binding int64) error {
	if t.command == nil {
		t.command, t.batch, t.binding = cmd, b, binding
		return nil
	}
	if t.command.ID != cmd.ID || t.batch.ID != b.ID || t.batch.Version != b.Version || t.binding != binding {
		return roles.ErrConflict
	}
	return nil
}

// confirmDownload 再次定位后调用内容方重验，绝不替换旧文件。
func (x *rosterSession) confirmDownload(s SelfAccess, t *exportDownloadTicket, e *exportEnvelope) error {
	before := t.roster
	// 第二次事务重新核对命令、批次截止、两份文件截止及实物版本。
	if err := x.prepareDownload(s, t); err != nil {
		return err
	}
	if before != t.roster {
		return roles.ErrConflict
	}
	if e.Daily != nil {
		return x.confirmDailyDownload(s, t, e)
	}
	content, err := x.exportContentFor(s, e.Request, true)
	if err != nil {
		return err
	}
	// 内容方按当前授权只重算行摘要，原行减少或工资行变化都不得发放。
	if content == nil || !exportDownloadMarks(t.batch.Kind, e.Marks, content.marks) {
		return roles.ErrForbidden
	}
	return x.auditExportDownload(t)
}

// confirmDailyDownload 先核受理原件及本次取件权，两者都成立才登记成功审计。
func (x *rosterSession) confirmDailyDownload(s SelfAccess, t *exportDownloadTicket, e *exportEnvelope) error {
	if err := x.checkExportManifest(t.batch, t.manifest, t.binding); err != nil {
		return err
	}
	if _, err := x.dailyContent(s, t.batch, e, true); err != nil {
		return err
	}
	return x.auditExportDownload(t)
}

// exportDownloadMarks 普通为原多重集合包含，工资为完整集合相等。
func exportDownloadMarks(kind string, before, current []string) bool {
	if kind == "PAYROLL" {
		return exportSameMarks(before, current)
	}
	return exportContainsMarks(before, current)
}

// auditExportDownload 审计只记录受控摘要和原批次版本。
func (x *rosterSession) auditExportDownload(t *exportDownloadTicket) error {
	q := t.query
	r := x.request("PER_EXPORT_DOWNLOAD", rand.Text(), x.exportObject(t.binding), []string{q.RequestId, q.BatchId, q.Version, q.Digest})
	r.ActionCode = "PER_EXPORT_DOWNLOAD"
	cmd, err := x.record(r, "DOWNLOAD", "COMPLETED")
	if err != nil {
		return err
	}
	_, err = x.log(cmd, fmt.Sprint(t.batch.ID), workLog{After: t.batch.Version, Receipt: t.roster.Digest})
	return err
}

// Download 新版文件只交还本人核权后的原始字节，重读时不得另行组装。
func (f *DailyFile) Download(now time.Time, check ExportRecheck) ([]byte, error) {
	if f == nil || now.Before(f.generated) || f.digest != sha256.Sum256(f.raw) {
		return nil, roles.ErrConflict
	}
	// 由受控下载事务复核原生成权、独立下载权和查看记录。
	if _, err := f.source.original(now, "DOWNLOAD", check); err != nil {
		return nil, err
	}
	return slices.Clone(f.raw), nil
}

// Name 沿用固定中文名，不读取姓名、工号和客户端文件名。
func (f *DailyFile) Name() string {
	return exportRequestName(&api.PersonnelExportRequest{Kind: "EXPORT"})
}

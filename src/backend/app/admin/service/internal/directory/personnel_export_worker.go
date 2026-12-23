// 导出任务以数据库租约恢复，进程内信号量只限制同时生成的工作簿数量。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	// 生成协议、受控持久实体与私有文件库。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportWorkers 限制同时生成的工作簿数量，未领取批次仍保留在数据库。
var exportWorkers = make(chan struct{}, 2)
var exportActive sync.Map

// exportRun 只携带原受理引用和本次未提交的实物。
type exportRun struct {
	request       string                   // 原请求号
	kind          string                   // 原导出种类
	digest        string                   // 原请求摘要
	trace         string                   // 原签发命令追踪号
	authorization string                   // 原账号及绑定摘要
	batch         int64                    // 原批次标识
	version       int64                    // 本次租约版本
	manifestRow   *ent.HcmPerArtifact      // 原清单记录
	manifest      perstore.MaterialObject  // 原清单文件
	original      *exportEnvelope          // 私有库恢复的原请求及 marks
	roster        *perstore.MaterialObject // 本次暂存的成品
}

// scheduleExport 创建提交后和按号回查均可唤起未结任务。
func (s SelfAccess) scheduleExport(request string, out *api.PersonnelExportReply) {
	if out == nil || out.State != "RECEIVED" && out.State != "PROCESSING" {
		return
	}
	key := fmt.Sprintf("%p/%d/%d/%s", s.Store, s.User.TenantID, s.User.BookID, out.BatchId)
	if _, busy := exportActive.LoadOrStore(key, true); busy {
		return
	}
	go (&exportRun{request: request}).background(s, key)
}

// background 后台期限独立于请求，重复回查由数据库租约串行化。
func (j *exportRun) background(s SelfAccess, key string) {
	defer exportActive.Delete(key)
	// 异常只记录固定标记和类型，不输出请求或文件内容。
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PER_EXPORT_INTERRUPTED %T", r)
		}
	}()
	// 等待执行也计入后台期限。
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	select {
	case exportWorkers <- struct{}{}:
		defer func() { <-exportWorkers }()
	case <-ctx.Done():
		return
	}
	j.run(ctx, s)
}

// run 生成失败只登记可回查失败，不把重取异常伪装成成功。
func (j *exportRun) run(ctx context.Context, s SelfAccess) {
	// 领取被拒绝时不猜测状态，下一次回查将重新读取。
	if err := s.exportClaim(ctx, j); err != nil {
		log.Printf("PER_EXPORT_CLAIM_REFUSED %T", err)
		return
	}
	err := j.readOriginal()
	if err == nil {
		err = s.exportFinish(ctx, j)
	}
	// 生成成功时成品已随事务提交，不做任何清理。
	if err == nil {
		return
	}
	j.abort(ctx, s, err)
}

// abort 登记可回查失败，并只在确认未提交时清理暂存成品。
func (j *exportRun) abort(ctx context.Context, s SelfAccess, cause error) {
	// 只记录错误类别，不输出请求、人员或文件内容。
	log.Printf("PER_EXPORT_FAILED %T", cause)
	orphan, err := s.exportFailure(ctx, j)
	if err != nil {
		log.Printf("PER_EXPORT_FAILURE_NOT_RECORDED %T", err)
	}
	// 失败事务内已确认批次没有任何副作用才清理，可能已提交的文件绝不删除。
	if orphan {
		cleanup.Finish(j.roster.Discard)
	}
}

// exportClaim 在独立写事务中领取原批次。
func (s SelfAccess) exportClaim(ctx context.Context, j *exportRun) error {
	_, err := rosterWork(ctx, s, true, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return nil, x.claimExport(s, j)
	})
	return err
}

// claimExport 核原身份、原清单和持久副作用后登记本次租约。
func (x *rosterSession) claimExport(s SelfAccess, j *exportRun) error {
	binding, err := x.exportIdentity(s)
	if err != nil {
		return err
	}
	// 命令和批次都按当前身份、绑定重新定位，不信任任务携带的引用。
	cmd, err := x.findExport(j.request, binding)
	if err != nil {
		return err
	}
	b, err := x.exportBatch(cmd, binding)
	if err != nil {
		return err
	}
	return x.reserveExport(j, cmd, b, binding)
}

// reserveExport 只有确认可领取才推进批次版本和租期。
func (x *rosterSession) reserveExport(j *exportRun, cmd *ent.HcmCommand, b *ent.HcmPerBatch, binding int64) error {
	if err := x.checkExportClaim(b, binding); err != nil {
		return err
	}
	if err := x.loadExportManifest(j, b, binding); err != nil {
		return err
	}
	j.batch, j.version, j.kind, j.digest = b.ID, b.Version+1, b.Kind, b.Digest
	j.trace, j.authorization = cmd.TraceID, x.exportObject(binding)
	return x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(b.Version)).SetState("PROCESSING").
		SetVersion(j.version).SetLeaseUntil(x.Now.Add(2 * time.Minute)).Exec(x.ctx)
}

// checkExportClaim 锁定原批次后确认仍在有效期内，且没有任何成品或切片副作用。
func (x *rosterSession) checkExportClaim(b *ent.HcmPerBatch, binding int64) error {
	if err := x.lockExportClaim(b, binding); err != nil {
		return err
	}
	// 到期批次不得领取；首次领取只接受未开始，续领只接受租期已到的处理中批次。
	if !x.Now.Before(b.ExpiresAt) || !exportClaimable(b, x.Now) {
		return roles.ErrConflict
	}
	// 任何领取都须确认没有成品和切片，已提交的副作用不得重复生成。
	empty, err := x.exportOutputsAbsent(b)
	if err == nil && !empty {
		return roles.ErrConflict
	}
	return err
}

// lockExportClaim 按原身份、成员和绑定锁定唯一批次，换绑、退会或企业变化一律拒绝。
func (x *rosterSession) lockExportClaim(b *ent.HcmPerBatch, binding int64) error {
	scope := perstore.BatchScope{Tenant: b.TenantID, Book: b.BookID, Owner: b.OwnerID, Binding: binding,
		Member: x.Actor.MembershipID, Command: b.CommandID, Digest: b.Digest, At: x.Now}
	_, err := scope.Progress(x.ctx, x.Tx)
	return err
}

// exportClaimable 未开始批次可直接领取，处理中批次仅在租期到期后续领。
func exportClaimable(b *ent.HcmPerBatch, now time.Time) bool {
	if b.State == "RECEIVED" {
		return true
	}
	return b.State == "PROCESSING" && b.LeaseUntil != nil && !now.Before(*b.LeaseUntil)
}

// loadExportManifest 每次领取都重新定位同一份 READY 清单，并核对受理登记的原件引用。
func (x *rosterSession) loadExportManifest(j *exportRun, b *ent.HcmPerBatch, binding int64) error {
	a, err := x.exportArtifact(b, "MANIFEST", []string{"READY"})
	if err != nil {
		return err
	}
	m, err := x.locateExport(a)
	if err != nil {
		return err
	}
	// 同一任务内续领不得替换清单，跨任务须与受理时登记的引用完全相同。
	if j.manifest.Key != "" && j.manifest != m {
		return roles.ErrConflict
	}
	if err = x.checkExportManifest(b, m, binding); err != nil {
		return err
	}
	j.manifestRow, j.manifest = a, m
	return nil
}

// checkExportManifest 批次登记的原清单键、版本、摘要和原账号绑定须与当前定位完全一致。
func (x *rosterSession) checkExportManifest(b *ent.HcmPerBatch, m perstore.MaterialObject, binding int64) error {
	var cfg exportFilter
	// 任一项不符都说明原清单已被替换或不再属于当前绑定，不得续领。
	if json.Unmarshal(b.Criteria, &cfg) != nil || cfg.Version != 1 || cfg.Authorization != x.exportObject(binding) ||
		cfg.Source != m.Key || cfg.SourceVersion != m.Version || cfg.MetaSum != m.Digest {
		return roles.ErrForbidden
	}
	return nil
}

// readOriginal 从私有清单恢复请求，忽略任何客户端后续改写。
func (j *exportRun) readOriginal() error {
	raw, err := j.manifest.Bytes()
	if err != nil {
		return err
	}
	original, err := decodeExportEnvelope(raw)
	if err != nil {
		return err
	}
	// 清单必须仍对应原命令、原种类及原请求摘要。
	if err = validateExportEnvelope(original, j.request, j.kind, j.digest); err != nil {
		return err
	}
	j.original = original
	return nil
}

// exportFinish 重验、成品、切片、归档和完成结论在同一事务提交。
func (s SelfAccess) exportFinish(ctx context.Context, j *exportRun) error {
	_, err := rosterWork(ctx, s, true, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		return nil, x.finishExport(s, j)
	})
	return err
}

// finishExport 只在原租约仍有效且 marks 完全相同时生成成品。
func (x *rosterSession) finishExport(s SelfAccess, j *exportRun) error {
	binding, err := x.exportIdentity(s)
	if err != nil {
		return err
	}
	// 完成前重新核查原命令、绑定、版本和租期边界。
	cmd, b, err := x.exportLeasedBatch(j, binding)
	if err != nil {
		return err
	}
	content, err := x.exportRevalidated(s, j)
	if err != nil {
		return err
	}
	return x.stageExport(j, cmd, b, content)
}

// exportRevalidated 后台按当前授权重算内容，行摘要与受理时不同即拒绝生成。
func (x *rosterSession) exportRevalidated(s SelfAccess, j *exportRun) (*exportContent, error) {
	content, err := x.exportContentFor(s, j.original.Request, false)
	if err != nil {
		return nil, err
	}
	// 后台不接受删行、改行或缺少工资计算结果。
	if !exportContentMatches(j.original, content) {
		return nil, roles.ErrForbidden
	}
	return content, nil
}

// stageExport 暂存本次成品后，在同一事务内登记文件、切片、归档和完成结论。
func (x *rosterSession) stageExport(j *exportRun, cmd *ent.HcmCommand, b *ent.HcmPerBatch, content *exportContent) error {
	var err error
	// 暂存对象只有随事务提交后才成为正式成品。
	if j.roster, err = perstore.StageImport("xlsx", content.raw); err != nil {
		return err
	}
	return x.publishExport(j, cmd, b, content)
}

// exportLeasedBatch 完成前重新核查原命令、绑定、版本和租期边界。
func (x *rosterSession) exportLeasedBatch(j *exportRun, binding int64) (*ent.HcmCommand, *ent.HcmPerBatch, error) {
	cmd, err := x.findExport(j.request, binding)
	if err != nil {
		return nil, nil, err
	}
	b, err := x.exportBatch(cmd, binding)
	if err != nil {
		return nil, nil, err
	}
	// 批次须仍是本次租约的版本，租期和取件截止都未到达。
	valid := b.ID == j.batch && b.State == "PROCESSING" && b.Version == j.version && b.LeaseUntil != nil
	if !valid || !x.Now.Before(*b.LeaseUntil) || !x.Now.Before(b.ExpiresAt) {
		return nil, nil, roles.ErrConflict
	}
	return cmd, b, nil
}

// exportContentMatches 后台不接受删行、改行或缺少工资计算结果。
func exportContentMatches(original *exportEnvelope, content *exportContent) bool {
	if original == nil || content == nil || len(content.raw) == 0 || !exportSameMarks(original.Marks, content.marks) {
		return false
	}
	return original.Request.Kind != "PAYROLL" || content.payroll != nil
}

// publishExport 成品与切片先登记，再完成两文件归档和批次状态。
func (x *rosterSession) publishExport(j *exportRun, cmd *ent.HcmCommand, b *ent.HcmPerBatch, content *exportContent) error {
	archive := exportArchiveRef(j.trace, b, "ROSTER", j.roster)
	if err := x.publishExportRoster(j, b, content, archive); err != nil {
		return err
	}
	// 批次按本次租约版本条件更新为完成，并释放租期。
	update := x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(j.version)).ClearLeaseUntil().
		SetVersion(j.version + 1).SetState("COMPLETED").SetFinishedAt(x.Now)
	if err := update.Exec(x.ctx); err != nil {
		return err
	}
	_, err := x.log(cmd, fmt.Sprint(b.ID), workLog{After: j.version + 1, Receipt: j.roster.Digest})
	return err
}

// publishExportRoster 普通文件 READY，工资文件及清单分别 ISSUED。
func (x *rosterSession) publishExportRoster(j *exportRun, b *ent.HcmPerBatch, content *exportContent, archive string) error {
	state := "READY"
	if b.Kind == "PAYROLL" {
		state = "ISSUED"
	}
	// 文件清单只记录行数、原账号绑定摘要及请求依赖摘要。
	manifest := exportManifest{Version: 1, Count: uint32(len(j.original.Marks)), Authorization: j.authorization,
		Dependencies: orgDigest(j.digest, j.original.Marks)}
	in := exportArtifactInput{batch: b, object: j.roster, kind: "ROSTER", state: state, manifest: manifest}
	if state == "ISSUED" {
		in.archive = archive
	}
	if _, err := x.linkExportArtifact(in); err != nil {
		return err
	}
	return x.finishPayrollExport(j, b, content, archive)
}

// finishPayrollExport 仅正式工资写切片，清单签发前须仍是领取时的同一原件。
func (x *rosterSession) finishPayrollExport(j *exportRun, b *ent.HcmPerBatch, content *exportContent, archive string) error {
	if b.Kind != "PAYROLL" {
		return nil
	}
	if err := content.payroll.persistExportSlices(b, archive); err != nil {
		return err
	}
	return x.reissueExportManifest(j, b)
}

// reissueExportManifest 完成事务内重新定位清单，与领取时记录不一致不得签发。
func (x *rosterSession) reissueExportManifest(j *exportRun, b *ent.HcmPerBatch) error {
	a, err := x.exportArtifact(b, "MANIFEST", []string{"READY"})
	if err != nil {
		return err
	}
	// 清单记录标识、版本、文件版本和摘要须与领取时完全相同。
	if a.ID != j.manifestRow.ID || a.Version != j.manifestRow.Version || a.FileVersion != j.manifest.Version || a.Digest != j.manifest.Digest {
		return roles.ErrConflict
	}
	return x.issueExportManifest(a, j.trace, b, &j.manifest)
}

// exportFailure 登记失败回执，并返回暂存成品是否已在事务内确认未被提交。
func (s SelfAccess) exportFailure(ctx context.Context, j *exportRun) (bool, error) {
	orphan := false
	_, err := rosterWork(ctx, s, true, func(x *rosterSession) (*api.PersonnelExportReply, error) {
		if err := x.failExport(s, j); err != nil {
			return nil, err
		}
		// 失败登记成立即说明没有任何成品或切片被提交。
		orphan = j.roster != nil
		return nil, nil
	})
	return orphan, err
}

// failExport 写事务的企业排他锁保证原完成事务已结束，读到的版本和副作用是确定事实。
func (x *rosterSession) failExport(s SelfAccess, j *exportRun) error {
	binding, err := x.exportIdentity(s)
	if err != nil {
		return err
	}
	// 仍按当前身份、绑定和原命令定位，失败不得登记到别的批次。
	cmd, err := x.findExport(j.request, binding)
	if err != nil {
		return err
	}
	b, err := x.exportBatch(cmd, binding)
	if err != nil {
		return err
	}
	return x.recordExportFailure(j, cmd, b)
}

// recordExportFailure 只有仍属本次租约且没有任何副作用时才登记失败。
func (x *rosterSession) recordExportFailure(j *exportRun, cmd *ent.HcmCommand, b *ent.HcmPerBatch) error {
	if b.ID != j.batch || b.State != "PROCESSING" || b.Version != j.version {
		return roles.ErrConflict
	}
	empty, err := x.exportOutputsAbsent(b)
	if err != nil {
		return err
	}
	// 已有成品或切片时不得把事实覆盖为失败。
	if !empty {
		return roles.ErrConflict
	}
	return x.markExportFailed(j, cmd, b)
}

// markExportFailed 失败结论与审计在同一条件更新内生效。
func (x *rosterSession) markExportFailed(j *exportRun, cmd *ent.HcmCommand, b *ent.HcmPerBatch) error {
	update := x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(j.version)).ClearLeaseUntil().
		SetVersion(j.version + 1).SetState("FAILED").SetFinishedAt(x.Now)
	if err := update.Exec(x.ctx); err != nil {
		return err
	}
	_, err := x.log(cmd, fmt.Sprint(b.ID), workLog{After: j.version + 1, Reason: "EXPORT_FAILED", Receipt: orgDigest(j.digest, j.version)})
	return err
}

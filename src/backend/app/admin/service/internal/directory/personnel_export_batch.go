// 导出批次只保存受控文件引用、身份摘要和稳定状态，不保存业务明文。
package directory

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	// 生成协议与受控持久实体。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// exportFilter 是数据库允许保存的受控清单定位信息。
type exportFilter struct {
	Version       int    `json:"version"`        // 清单结构版本
	Source        string `json:"sourceRef"`      // 私有清单对象键
	SourceVersion string `json:"sourceVersion"`  // 私有清单版本
	MetaSum       string `json:"criteriaDigest"` // 私有清单摘要
	Authorization string `json:"authorization"`  // 原账号及绑定摘要
	Scope         string `json:"scope"`          // 同范围互斥摘要
	Columns       string `json:"columns"`        // 原行摘要集合摘要
	Dependencies  string `json:"dependencies"`   // 授权及请求依赖摘要
}

// exportManifest 是文件记录可公开的计数和受控摘要。
type exportManifest struct {
	Version       int    `json:"version"`       // 清单结构版本
	Count         uint32 `json:"count"`         // 原完整行数
	Authorization string `json:"authorization"` // 原账号及绑定摘要
	Dependencies  string `json:"dependencies"`  // 原请求及范围摘要
}

// exportEnvelope 私有 JSON 仅含原请求和全量稳定行摘要。
type exportEnvelope struct {
	Request *api.PersonnelExportRequest `json:"request"` // 服务端冻结的原请求
	Marks   []string                    `json:"marks"`   // 创建时核准的完整行摘要
}

// exportAcceptance 汇总一次受理所需的服务端对象。
type exportAcceptance struct {
	request  *api.PersonnelExportRequest // 原请求的独立副本
	marks    []string                    // 内容方核准的行摘要
	binding  int64                       // 当前有效自然人绑定
	scope    string                      // 同范围互斥键
	manifest *perstore.MaterialObject    // 本次暂存的私有清单
}

// receiveExport 重放读取原回执，新请求才校验快照、限流和登记。
func (x *rosterSession) receiveExport(s SelfAccess, a *exportAcceptance) (*api.PersonnelExportReply, error) {
	// 每次受理都重取当前自然人绑定，换绑后的原号不得沿用。
	binding, err := x.exportIdentity(s)
	if err != nil {
		return nil, err
	}
	a.binding = binding
	// 同号已有命令时只重放原回执，不重复校验旧快照或计费。
	cmd, err := x.findExport(a.request.RequestId, binding)
	if err != nil || cmd != nil {
		return x.replayExport(a, cmd, err)
	}
	if a.marks, err = x.exportApproval(s, a.request); err != nil {
		return nil, err
	}
	a.scope = exportScopeDigest(a.request)
	return x.registerExport(a)
}

// replayExport 同号改意图拒绝，同意图不重复校验旧快照或计费。
func (x *rosterSession) replayExport(a *exportAcceptance, cmd *ent.HcmCommand, err error) (*api.PersonnelExportReply, error) {
	if err != nil {
		return nil, err
	}
	if cmd.RequestDigest != orgDigest(a.request) {
		return nil, roles.ErrConflict
	}
	return x.exportCommandProgress(cmd, a.binding)
}

// exportIdentity 每次操作重取当前目录、自然人绑定和成员授权。
func (x *rosterSession) exportIdentity(s SelfAccess) (int64, error) {
	var err error
	if x.access.db == nil {
		x.access, err = s.personnelSnapshot(x.ctx, x.Tx.Client(), x.Now)
		if err != nil {
			return 0, err
		}
	}
	// 只接受当前自然人的唯一有效绑定。
	return x.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.Actor.UserID)),
		hcmpersonbinding.PersonKey(x.access.q.Actor), hcmpersonbinding.BoundAtLTE(x.Now), hcmpersonbinding.EndedAtIsNil()).OnlyID(x.ctx)
}

// exportObject 固定原账号、成员、账套和自然人绑定。
func (x *rosterSession) exportObject(binding int64) string {
	a := x.Actor
	return orgDigest("PER_EXPORT", a.TenantID, a.BookID, a.UserID, a.MembershipID, binding)
}

// findExport 命令查找不采用请求正文中的账号或批次信息。
func (x *rosterSession) findExport(request string, binding int64) (*ent.HcmCommand, error) {
	if !validKey(request) {
		return nil, roles.ErrInvalid
	}
	cmd, err := x.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(int64(x.Actor.TenantID)), hcmcommand.BookID(x.Actor.BookID),
		hcmcommand.ActorKey(accessPrincipal(x.Actor)), hcmcommand.ActionCode("PER_EXPORT"), hcmcommand.RequestKey(request)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	// 换绑后即使请求号相同也不能读取旧命令。
	if err == nil && cmd.ObjectKey != x.exportObject(binding) {
		return nil, roles.ErrForbidden
	}
	return cmd, err
}

// progressExport 按原命令读取批次，不把缺失任务当作空结果。
func (x *rosterSession) progressExport(s SelfAccess, request string) (*api.PersonnelExportReply, error) {
	binding, err := x.exportIdentity(s)
	if err != nil {
		return nil, err
	}
	// 没有原命令时按未找到处理，不把缺失任务当作空结果。
	cmd, err := x.findExport(request, binding)
	if err != nil || cmd == nil {
		if err == nil {
			err = roles.ErrNotFound
		}
		return nil, err
	}
	return x.exportCommandProgress(cmd, binding)
}

// exportCommandProgress 到期先回 EXPIRED，不读取可能已被清理的签发实物。
func (x *rosterSession) exportCommandProgress(cmd *ent.HcmCommand, binding int64) (*api.PersonnelExportReply, error) {
	b, err := x.exportBatch(cmd, binding)
	if err != nil {
		return nil, err
	}
	// 截止时刻起只返回受理号、批次、种类、时刻和状态。
	if !x.Now.Before(b.ExpiresAt) {
		return expiredReply(cmd, b)
	}
	if b.State != "COMPLETED" {
		return exportReply(cmd, b, nil)
	}
	// 未到期的完成批次才定位签发文件，并补充版本、摘要和行数。
	artifact, err := x.exportArtifact(b, "ROSTER", exportArtifactStates(b.Kind))
	if err != nil {
		return nil, err
	}
	return exportReply(cmd, b, artifact)
}

// expiredReply 到期回执只含非敏受理信息，版本、摘要和行数一律不再返回。
func expiredReply(cmd *ent.HcmCommand, b *ent.HcmPerBatch) (*api.PersonnelExportReply, error) {
	out, err := exportReply(cmd, b, nil)
	if err == nil {
		out.State = "EXPIRED"
	}
	return out, err
}

// exportBatch 批次必须同时匹配命令、原人、绑定、账套和请求摘要。
func (x *rosterSession) exportBatch(cmd *ent.HcmCommand, binding int64) (*ent.HcmPerBatch, error) {
	if cmd == nil {
		return nil, roles.ErrNotFound
	}
	b, err := x.Tx.HcmPerBatch.Query().Where(hcmperbatch.TenantID(cmd.TenantID), hcmperbatch.BookID(x.Actor.BookID),
		hcmperbatch.CommandID(cmd.ID), hcmperbatch.OwnerID(int64(x.Actor.UserID)), hcmperbatch.BindingID(binding),
		hcmperbatch.Digest(cmd.RequestDigest)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return b, err
}

// exportReply 从持久文件记录构造唯一版本回执。
func exportReply(cmd *ent.HcmCommand, b *ent.HcmPerBatch, a *ent.HcmPerArtifact) (*api.PersonnelExportReply, error) {
	out := &api.PersonnelExportReply{RequestId: cmd.RequestKey, BatchId: fmt.Sprint(b.ID), State: b.State, Kind: b.Kind,
		ExpiresAt: b.ExpiresAt.UTC().Format(time.RFC3339Nano)}
	if b.State == "FAILED" {
		out.Issue = "EXPORT_FAILED"
	}
	if b.FinishedAt != nil {
		out.GeneratedAt = b.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	// 没有签发文件时只返回受理信息。
	if a == nil {
		return out, nil
	}
	return exportIssuedReply(out, a)
}

// exportIssuedReply 文件清单版本受控时才补充版本、摘要和行数。
func exportIssuedReply(out *api.PersonnelExportReply, a *ent.HcmPerArtifact) (*api.PersonnelExportReply, error) {
	var manifest exportManifest
	if json.Unmarshal(a.Manifest, &manifest) != nil || manifest.Version != 1 {
		return nil, roles.ErrConflict
	}
	out.Version, out.Digest, out.Rows = a.FileVersion, a.Digest, manifest.Count
	return out, nil
}

// exportRequestValid 在校验授权前拒绝空请求、异种条件和无快照请求。
func exportRequestValid(q *api.PersonnelExportRequest) bool {
	if q == nil || !validKey(q.RequestId) {
		return false
	}
	if q.Kind == "EXPORT" {
		return q.Roster != nil && q.Payroll == nil && q.Roster.Snapshot != ""
	}
	return q.Kind == "PAYROLL" && q.Payroll != nil && q.Roster == nil && q.Payroll.Snapshot != ""
}

// exportScopeDigest 字段顺序、页码、页大小、排序和瞬时快照都不改变业务范围。
func exportScopeDigest(q *api.PersonnelExportRequest) string {
	return orgDigest("PER_EXPORT_SCOPE", q.Kind, exportScopeQuery(q), exportScopeFields(q))
}

// exportScopeQuery 对原查询的独立副本移除分页、排序和快照。
func exportScopeQuery(q *api.PersonnelExportRequest) any {
	if q.Kind == "EXPORT" {
		out := proto.Clone(q.Roster).(*api.PersonnelRosterQuery)
		out.Page, out.Size, out.Snapshot = 0, 0, ""
		out.OrderBy, out.Descending = "", false
		return out
	}
	out := proto.Clone(q.Payroll).(*api.PersonnelPayrollQuery)
	out.Page, out.Size, out.Snapshot = 0, 0, ""
	return out
}

// exportScopeFields 字段排序去重后才参与范围摘要，顺序和重复不形成新范围。
func exportScopeFields(q *api.PersonnelExportRequest) []string {
	out := append([]string{}, q.Fields...)
	slices.Sort(out)
	return slices.Compact(out)
}

// checkExportCapacity 企业写锁内执行全类型分钟额度和同范围互斥。
func (x *rosterSession) checkExportCapacity(kind, scope string) error {
	q := x.Tx.HcmPerBatch.Query().Where(hcmperbatch.TenantID(int64(x.Actor.TenantID)), hcmperbatch.BookID(x.Actor.BookID))
	// 同人同账套的滚动窗口内全部种类合计不超过文件额度。
	used, err := q.Clone().Where(hcmperbatch.OwnerID(int64(x.Actor.UserID)), hcmperbatch.CreatedAtGT(x.Now.Add(-ExportWindow))).Count(x.ctx)
	if err != nil {
		return err
	}
	if used >= 10 {
		return ErrImportLimit
	}
	// 同类同范围仍有未结批次时拒绝，防止并发重复生成。
	busy, err := q.Where(hcmperbatch.Kind(kind), hcmperbatch.ScopeDigest(scope),
		hcmperbatch.StateIn("RECEIVED", "PROCESSING")).Exist(x.ctx)
	if err == nil && busy {
		return roles.ErrConflict
	}
	return err
}

// registerExport 暂存清单后原子登记命令、批次、文件及受理审计。
func (x *rosterSession) registerExport(a *exportAcceptance) (*api.PersonnelExportReply, error) {
	if err := x.checkExportCapacity(a.request.Kind, a.scope); err != nil {
		return nil, err
	}
	if err := x.stageExportManifest(a); err != nil {
		return nil, err
	}
	return x.persistExportAcceptance(a)
}

// persistExportAcceptance 受理按工作会话请求构造，保持原摘要序列化。
func (x *rosterSession) persistExportAcceptance(a *exportAcceptance) (*api.PersonnelExportReply, error) {
	cmd, b, err := x.acceptExportCommand(a)
	if err != nil {
		return nil, err
	}
	if err = x.linkAcceptanceManifest(a, cmd, b); err != nil {
		return nil, err
	}
	// 受理审计失败时整笔回滚，暂存清单由入口清理。
	_, err = x.log(cmd, fmt.Sprint(b.ID), workLog{After: b.Version, Receipt: b.Digest})
	if err != nil {
		return nil, err
	}
	return exportReply(cmd, b, nil)
}

// acceptExportCommand 先登记受理命令，再建立只含受控引用的原批次。
func (x *rosterSession) acceptExportCommand(a *exportAcceptance) (*ent.HcmCommand, *ent.HcmPerBatch, error) {
	// 操作摘要沿用工作会话序列化，动作码改用独立导出动作。
	r := x.request("PER_EXPORT", a.request.RequestId, x.exportObject(a.binding), a.request)
	r.ActionCode = "PER_EXPORT"
	cmd, err := x.record(r, "EXPORT", "ACCEPTED")
	if err != nil {
		return nil, nil, err
	}
	b, err := x.saveExportBatch(a, cmd)
	return cmd, b, err
}

// saveExportBatch 数据库仅保存私有清单的受控引用和摘要。
func (x *rosterSession) saveExportBatch(a *exportAcceptance, cmd *ent.HcmCommand) (*ent.HcmPerBatch, error) {
	m := a.manifest
	cfg := exportFilter{Version: 1, Source: m.Key, SourceVersion: m.Version, MetaSum: m.Digest,
		Authorization: x.exportObject(a.binding), Scope: a.scope, Columns: orgDigest(a.marks), Dependencies: orgDigest(cmd.RequestDigest, x.Guard)}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	return x.Tx.HcmPerBatch.Create().SetTenantID(cmd.TenantID).SetBookID(x.Actor.BookID).SetKind(a.request.Kind).
		SetOwnerID(int64(x.Actor.UserID)).SetBindingID(a.binding).SetCommandID(cmd.ID).SetScopeDigest(a.scope).SetCriteria(raw).
		SetSnapshotVersion(x.Guard).SetDigest(cmd.RequestDigest).SetState("RECEIVED").SetCreatedAt(x.Now).SetExpiresAt(x.Now.Add(24 * time.Hour)).Save(x.ctx)
}

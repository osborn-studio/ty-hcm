// 持久受理与原命令、受控文件和事件保持原子一致。
package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// importFilter 数据库只保存受控引用、期间和版本摘要。
type importFilter struct {
	Version       int    `json:"version"`
	First         string `json:"first"`
	Last          string `json:"last"`
	Template      string `json:"template"`
	Source        string `json:"sourceRef"`
	Meta          string `json:"criteriaRef"`
	MetaSum       string `json:"criteriaDigest"`
	Authorization string `json:"authorization"`
	Rule          string `json:"dependencies,omitempty"`
}

// receive 同一原始请求只关联一个命令，新请求不得占用相同活动范围。
func (x *importSession) receive(u *importUpload) (*api.PersonnelImportProgressReply, error) {
	var expected importUpload
	expected.plan = u.plan
	if expected.prepare(x) != nil || u.chunks.Scope != expected.chunks.Scope {
		return nil, roles.ErrForbidden
	}
	p := u.plan
	cmd, err := x.findImport(p.Request)
	if err != nil {
		return nil, err
	}
	// 受理已存在时只返回原进度，不能覆盖同号不同内容。
	if cmd != nil {
		if cmd.RequestDigest != orgDigest(p) {
			return nil, roles.ErrConflict
		}
		return x.progress(cmd)
	}
	return x.register(u)
}

// findImport 先查原账号在当前账套的请求，再校验自然人绑定。
func (x *importSession) findImport(request string) (*ent.HcmCommand, error) {
	if !validKey(request) {
		return nil, roles.ErrInvalid
	}
	cmd, err := x.Tx.HcmCommand.Query().Where(hcmcommand.TenantID(x.access.q.Tenant), hcmcommand.BookID(x.Actor.BookID),
		hcmcommand.ActorKey(accessPrincipal(x.Actor)), hcmcommand.RequestKey(request), hcmcommand.ActionCode("PER_IMPORT")).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	// 只有原人可以获得旧命令。
	if err != nil {
		return nil, err
	}
	if cmd.ObjectKey != x.objectKey() {
		return nil, roles.ErrForbidden
	}
	return cmd, nil
}

// objectKey 固定原始门店来源，禁止目录重用标识后读取旧任务。
func (x *importSession) objectKey() string { return orgDigest([]any{x.object, x.store, x.binding}) }

// register 同一事务内登记源文件、批次和操作审计。
func (x *importSession) register(u *importUpload) (*api.PersonnelImportProgressReply, error) {
	p := u.plan
	scope := orgDigest([]string{x.store, p.Source, p.First, p.Last, p.Tab})
	if err := x.checkCapacity(scope); err != nil {
		return nil, err
	}
	rq := x.request("PER_IMPORT", p.Request, x.objectKey(), p)
	rq.ActionCode = "PER_IMPORT"
	// 使用人事请求唯一键。
	cmd, err := x.record(rq, "IMPORT", "ACCEPTED")
	if err != nil {
		return nil, err
	}
	row, err := x.saveBatch(u, cmd, scope)
	if err != nil {
		return nil, err
	}
	return x.archiveSource(u, cmd, row)
}

// archiveSource 原始文件和依据保存在同一私有库。
func (x *importSession) archiveSource(u *importUpload, cmd *ent.HcmCommand, row *ent.HcmPerBatch) (*api.PersonnelImportProgressReply, error) {
	var err error
	if err = x.link(row, u.file, "SOURCE", importStats{Version: 1}); err != nil {
		return nil, err
	}
	_, err = x.log(cmd, fmt.Sprint(row.ID), workLog{After: 1, Receipt: row.Digest})
	u.keep = err == nil
	return importReply(row), err
}

// checkCapacity 同类范围的并发受理和分钟频率均由企业写锁保护。
func (x *importSession) checkCapacity(scope string) error {
	q := x.Tx.HcmPerBatch.Query().Where(hcmperbatch.TenantID(x.access.q.Tenant), hcmperbatch.BookID(x.Actor.BookID))
	n, err := q.Clone().Where(hcmperbatch.OwnerID(int64(x.Actor.UserID)), hcmperbatch.CreatedAtGT(x.Now.Add(-time.Minute))).Count(x.ctx)
	if err != nil {
		return err
	}
	if n >= 10 {
		return ErrImportLimit
	}
	// 频率和同时处理的范围分别控制。
	busy, err := q.Where(hcmperbatch.Kind("IMPORT"), hcmperbatch.ScopeDigest(scope), hcmperbatch.StateIn("RECEIVED", "CHECKING", "PROCESSING")).Exist(x.ctx)
	if err != nil {
		return err
	}
	if busy {
		return roles.ErrConflict
	}
	return nil
}

// saveBatch 文件和映射在受理之后都不可更换。
func (x *importSession) saveBatch(u *importUpload, cmd *ent.HcmCommand, scope string) (*ent.HcmPerBatch, error) {
	p := u.plan
	rule, err := x.signature(p)
	if err != nil {
		return nil, err
	}
	cfg := importFilter{Version: 1, Source: p.Source, First: p.First, Last: p.Last, Template: p.Template, Meta: u.meta.Key, MetaSum: u.meta.Digest, Authorization: x.objectKey(), Rule: rule}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	// 未取得审批配置仍可预检，不能签认。
	return x.Tx.HcmPerBatch.Create().SetTenantID(cmd.TenantID).SetBookID(x.Actor.BookID).SetKind("IMPORT").SetOwnerID(int64(x.Actor.UserID)).
		SetBindingID(x.binding).SetCommandID(cmd.ID).SetScopeDigest(scope).SetCriteria(raw).SetSnapshotVersion(x.Guard).
		SetDigest(cmd.RequestDigest).SetState("RECEIVED").SetCreatedAt(x.Now).SetExpiresAt(x.Now.Add(24 * time.Hour)).Save(x.ctx)
}

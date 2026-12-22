// 预检按持久任务领取，可在原会话回查时恢复。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	// 只读原批受理和受控文件。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"log"
	"sync"
	"time"
)

// importWorkers 限制同时解压的任务数，未领取的批次仍留在受理表。
var importWorkers = make(chan struct{}, 2)
var importActive sync.Map

// importRun 只跨事务保存服务端对象引用及原始受理摘要。
type importRun struct {
	id, request    string
	batch, version int64
	digest         string
	cfg            importFilter
	file           perstore.MaterialObject
	stats          importStats
	report         *perstore.MaterialObject
	original       originalIndex
	groups         []perfile.Group
	mode           string
}

// scheduleImport 同一进程合并重复查询，多进程由数据库租期串行化。
func (s SelfAccess) scheduleImport(q *api.PersonnelImportQueryRequest, out *api.PersonnelImportProgressReply) {
	if out.State != "RECEIVED" && out.State != "CHECKING" {
		return
	}
	key := fmt.Sprintf("%p/%d/%d/%s", s.Store, s.User.TenantID, s.User.BookID, out.BatchId)
	if _, busy := importActive.LoadOrStore(key, true); busy {
		return
	}
	job := &importRun{id: q.ObjectId, request: q.RequestId}
	go job.background(s, key)
}

// background 处理期限独立于普通请求。意外退出后只能凭原受理恢复。
func (j *importRun) background(s SelfAccess, key string) {
	defer importActive.Delete(key)
	defer func() {
		if recover() != nil {
			log.Print("PER_IMPORT_INTERRUPTED")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	// 等待执行也计入后台期限。
	defer cancel()
	select {
	case importWorkers <- struct{}{}:
		defer func() { <-importWorkers }()
	case <-ctx.Done():
		return
	}
	j.run(ctx, s)
}

// run 领取失败时不猜测状态，下一次回查将重新读取。
func (j *importRun) run(ctx context.Context, s SelfAccess) {
	if err := s.fileWork(ctx, j.id, true, j.claim); err != nil || j.batch == 0 {
		return
	}
	if err := j.process(); err != nil {
		return
	}
	if err := s.fileWork(ctx, j.id, true, j.finish); err != nil && j.report != nil {
		cleanup.Finish(j.report.Discard)
	}
}

// claim 从原始命令取得批次，不接受任务调用方携带的文件或人员编号。
func (j *importRun) claim(x *importSession) error {
	cmd, err := x.findImport(j.request)
	if err != nil {
		return err
	}
	b, err := x.batch(cmd)
	if err != nil {
		return err
	}
	// 失效批次不得重新领取。
	if !x.Now.Before(b.ExpiresAt) {
		return roles.ErrConflict
	}
	if err = j.canClaim(x, b); err != nil {
		return err
	}
	if json.Unmarshal(b.Criteria, &j.cfg) != nil || j.cfg.Authorization != x.objectKey() {
		return roles.ErrForbidden
	}
	return j.reserve(x, b)
}

// reserve 拿到源文件引用后再登记本次处理版本。
func (j *importRun) reserve(x *importSession, b *ent.HcmPerBatch) error {
	if err := j.source(x, b); err != nil {
		return err
	}
	j.batch, j.version, j.digest = b.ID, b.Version+1, b.Digest
	return x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(b.Version)).SetState("CHECKING").
		SetVersion(j.version).SetLeaseUntil(x.Now.Add(2 * time.Minute)).Exec(x.ctx)
}

// canClaim 过期后先检查是否已有持久结果，只有确认空白才可以重算。
func (j *importRun) canClaim(x *importSession, b *ent.HcmPerBatch) error {
	q := perstore.BatchScope{Tenant: b.TenantID, Book: b.BookID, Owner: b.OwnerID, Binding: x.binding, Member: x.Actor.MembershipID,
		Command: b.CommandID, Digest: b.Digest, At: x.Now}
	v, err := q.Progress(x.ctx, x.Tx)
	if err != nil {
		return err
	}
	if v.Decision == "START" {
		return nil
	}
	// 纯预检没有外部投递，原事务未提交时可凭空回执恢复。
	if b.State == "CHECKING" && v.Decision == "VERIFY" && v.Files == 0 && v.Accepted == 0 {
		return nil
	}
	return roles.ErrConflict
}

// source 每次领取和完成时都重新定位原件。
func (j *importRun) source(x *importSession, b *ent.HcmPerBatch) error {
	a, err := x.artifact(b, "SOURCE")
	if err != nil {
		return err
	}
	m, err := x.locate(a)
	if err != nil {
		return err
	}
	// 同一租期内禁止替换源文件。
	if j.file.Key != "" && j.file != m {
		return roles.ErrConflict
	}
	j.file = m
	return nil
}

// finish 结果和任务版本原子落地。旧租约归来不能覆盖已经恢复的任务。
func (j *importRun) finish(x *importSession) error {
	cmd, err := x.findImport(j.request)
	if err != nil {
		return err
	}
	b, err := x.batch(cmd)
	if err != nil {
		return err
	}
	// 对照锁内时刻和领取版本。
	if b.ID != j.batch || b.State != "CHECKING" || b.Version != j.version || b.LeaseUntil == nil || !x.Now.Before(*b.LeaseUntil) || !x.Now.Before(b.ExpiresAt) {
		return roles.ErrConflict
	}
	if err = j.source(x, b); err != nil {
		return err
	}
	return j.publish(x, b)
}

// publish 解析失败也是原批的终态，不能当作无错误的空表。
func (j *importRun) publish(x *importSession, b *ent.HcmPerBatch) error {
	update := x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(j.version)).ClearLeaseUntil().SetVersion(j.version + 1)
	if j.report == nil {
		return update.SetState("FAILED").SetFinishedAt(x.Now).Exec(x.ctx)
	}
	if err := j.persistGroups(x, b); err != nil {
		return err
	}
	if err := x.link(b, j.report, "REPORT", j.stats); err != nil {
		return err
	}
	return update.SetState("WAITING").Exec(x.ctx)
}

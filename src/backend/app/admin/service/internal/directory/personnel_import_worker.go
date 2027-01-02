// 预检按持久任务领取，可在原会话回查时恢复。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 只读原批受理和受控文件。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"sync"
	"time"
)

// importWorkers 限制同时解压的任务数，未领取的批次仍留在受理表。
var importWorkers = make(chan struct{}, 2)
var importActive sync.Map

// importRun 只跨事务保存服务端对象引用及原始受理摘要。
type importRun struct {
	task           int64 // 回执给出的真实批号，领取后仍按原命令独立核对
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
	id, err := per.RecordID(out.BatchId)
	if err != nil {
		return
	}
	key := fmt.Sprintf("%p/%d/%d/%s", s.Store, s.User.TenantID, s.User.BookID, out.BatchId)
	if _, busy := importActive.LoadOrStore(key, true); busy {
		return
	}
	job := &importRun{task: id, id: q.ObjectId, request: q.RequestId}
	// 登记后停机时会限时等它办完。
	personnelJobs.start(func() { job.background(s, key) })
}

// background 处理期限独立于普通请求。意外退出后只能凭原受理恢复。
func (j *importRun) background(s SelfAccess, key string) {
	defer importActive.Delete(key)
	runPersonnelJob("IMPORT", importWorkers, func(ctx context.Context) error { return j.run(ctx, s) })
}

// run 领取失败时不猜测状态，下一次回查将重新读取。
func (j *importRun) run(ctx context.Context, s SelfAccess) error {
	if err := j.importWork(ctx, s, j.claim); err != nil {
		return err
	}
	// 其他工作者持有租约时不继续处理。
	if j.batch == 0 {
		return roles.ErrForbidden
	}
	if err := j.process(); err != nil {
		return err
	}
	// 完成失败仍清理未登记的报告。
	err := j.importWork(ctx, s, j.finish)
	if err != nil && j.report != nil {
		personnelCleanup(j.report.Discard)
	}
	return err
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
	if b.ID != j.task || !x.Now.Before(b.ExpiresAt) {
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

// ImportCheckpoint 按原批已选组及其持久状态重建，不读客户端状态。
type ImportCheckpoint struct {
	State   string                 // 与批次完成分离的人组状态
	Attempt perstore.ImportAttempt // 真实受理账套原组和全部行
}

// ImportRecovery 为同一租约下的原人组批量回查；绝不自行发单。
type ImportRecovery struct {
	Lease  perstore.ImportLease                                                  // 同一账套批次及原始上传截止
	Groups []ImportCheckpoint                                                    // 该批待核的人组
	Lookup func([]perstore.ImportRef) (map[string]perstore.ImportReceipt, error) // 查原命令和每行子命令
	Check  func([]perstore.ImportRef) (map[string]bool, error)                   // 复验本次确未受理的全组权限和业务条件
}

// ImportStep 仅返回原尝试下允许的下一步，禁止改用新命令键。
type ImportStep struct {
	Ref    perstore.ImportRef // 原批、组及原尝试
	State  string             // 未受理前不越过 SELECTED
	Action string             // 复用批次租约动作
}

// Recover 未过租约及终态只回读，不因批次完成改写任何人组结论。
func (r ImportRecovery) Recover(now time.Time) ([]ImportStep, error) {
	steps, err := r.initial(now)
	if err != nil {
		return nil, err
	}
	if r.Lease.State != "PROCESSING" || steps[0].Action != "VERIFY" {
		return steps, nil
	}
	return r.recoverProcessing(now, steps)
}

// recoverProcessing 先整批查证，只有明确未收的组进入续办前复核。
func (r ImportRecovery) recoverProcessing(now time.Time, steps []ImportStep) ([]ImportStep, error) {
	if r.Lookup == nil {
		return nil, roles.ErrConflict
	}
	receipts, err := r.Lookup(importRefs(steps, "VERIFY"))
	if err != nil {
		return nil, err
	}
	for i, c := range r.Groups {
		steps[i] = c.reconcile(r.Lease, now, receipts[c.Attempt.Ref.Attempt])
	}
	return r.authorize(steps)
}

// initial 拒绝混入其他批次、虚构账套及重复人组或尝试。
func (r ImportRecovery) initial(now time.Time) ([]ImportStep, error) {
	if !r.distinct() {
		return nil, roles.ErrConflict
	}
	steps := make([]ImportStep, len(r.Groups))
	for i, c := range r.Groups {
		v := c.Attempt.Ref
		// 不提供证据时过期执行只会要求核查。
		action, err := r.Lease.Decide(now, c.Attempt, perstore.ImportReceipt{})
		if err != nil {
			return nil, err
		}
		steps[i] = ImportStep{Ref: v, State: c.State, Action: action}
	}
	return steps, nil
}

// distinct 同批组、尝试和物理行到原件的对应均不可重复。
func (r ImportRecovery) distinct() bool {
	if len(r.Groups) == 0 || len(r.Groups) > perfile.MaxRows {
		return false
	}
	first := r.Groups[0].Attempt.Ref
	keys, groups, attempts := map[string]bool{}, map[int64]bool{}, map[string]bool{}
	items, rows := map[int64]bool{}, map[int]bool{}
	for _, c := range r.Groups {
		v := c.Attempt.Ref
		if !c.sameBatch(first) || keys[v.Key] || groups[v.Group] || attempts[v.Attempt] {
			return false
		}
		keys[v.Key], groups[v.Group], attempts[v.Attempt] = true, true, true
		// 不允许不同人的原文件行或对应 item 重叠。
		if !c.distinctItems(items, rows) {
			return false
		}
	}
	return true
}

// distinctItems 物理位置和文件项按整批校验，所有组合计也不能超过行数上限。
func (c ImportCheckpoint) distinctItems(items map[int64]bool, rows map[int]bool) bool {
	for n, id := range c.Attempt.Items {
		if items[id] || rows[n] || len(rows) >= perfile.MaxRows {
			return false
		}
		items[id], rows[n] = true, true
	}
	return true
}

// sameBatch 不把未选择的其他人员带入恢复。
func (c ImportCheckpoint) sameBatch(first perstore.ImportRef) bool {
	v := c.Attempt.Ref
	if v.Tenant != first.Tenant || v.Book != first.Book || v.Batch != first.Batch {
		return false
	}
	switch c.State {
	case "SELECTED", "ACCEPTED", "APPLIED", "FAILED":
		return true
	}
	return false
}

// importRefs 回查只传递受控标识，无原始列或未选人员。
func importRefs(steps []ImportStep, action string) []perstore.ImportRef {
	var refs []perstore.ImportRef
	for _, v := range steps {
		if v.Action == action {
			refs = append(refs, v.Ref)
		}
	}
	return refs
}

// reconcile 某组证据不全或与原状态矛盾时留待核对，其他组独立。
func (c ImportCheckpoint) reconcile(lease perstore.ImportLease, now time.Time, p perstore.ImportReceipt) ImportStep {
	step := ImportStep{Ref: c.Attempt.Ref, State: c.State, Action: "VERIFY"}
	action, err := lease.Decide(now, c.Attempt, p)
	if err != nil {
		return step
	}
	// 已收不能重发，已采用不得倒退，失败组不得原地重开。
	if c.State == "FAILED" || action == "RESUME" && c.State != "SELECTED" {
		return step
	}
	if action == "ADOPT" {
		if c.State == "APPLIED" && p.State != "APPLIED" {
			return step
		}
		step.State = p.State
	}
	step.Action = action
	return step
}

// authorize 复核的是原尝试整组权限，未返回肯定结论不得续办。
func (r ImportRecovery) authorize(steps []ImportStep) ([]ImportStep, error) {
	refs := importRefs(steps, "RESUME")
	if len(refs) == 0 {
		return steps, nil
	}
	if r.Check == nil {
		return nil, roles.ErrForbidden
	}
	allowed, err := r.Check(refs)
	if err != nil {
		return nil, err
	}
	// 不再具备权限的尝试不进入写事务。
	for i, v := range steps {
		if v.Action == "RESUME" && !allowed[v.Ref.Attempt] {
			steps[i].Action = "VERIFY"
		}
	}
	return steps, nil
}

// RecoverStored 原命令查证和批量关联核对共享调用方的主库事务；不完整的组只可回查。
func (r ImportRecovery) RecoverStored(ctx context.Context, db *ent.Client, now time.Time) ([]ImportStep, error) {
	lookup := r.Lookup
	if lookup == nil {
		return nil, roles.ErrConflict
	}
	r.Lookup = func(refs []perstore.ImportRef) (map[string]perstore.ImportReceipt, error) {
		saved, err := lookup(refs)
		if err != nil {
			return nil, err
		}
		// 先取得原命令回执，再批量核对主库记录是否一致。
		ledger, err := perstore.LoadImportLedger(ctx, db, refs)
		if err != nil {
			return nil, err
		}
		return r.confirmed(ledger, saved), nil
	}
	return r.Recover(now)
}

// confirmed 省略不符组的回执，Recover 会判为只查原指令。
func (r ImportRecovery) confirmed(ledger perstore.ImportLedger, saved map[string]perstore.ImportReceipt) map[string]perstore.ImportReceipt {
	confirmed := map[string]perstore.ImportReceipt{}
	for _, g := range r.Groups {
		k := g.Attempt.Ref.Attempt
		if ledger.Confirms(g.Attempt, saved[k]) {
			confirmed[k] = saved[k]
		}
	}
	return confirmed
}

// 先原子选组，已选的组只能由原命令恢复处理。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// reserveGroups 企业锁内先查回执，禁止重放刚刚处理成功的组。
func (a *applyRun) reserveGroups(x *importSession) error {
	b, err := x.applyBatch(a.in.Batch)
	if err != nil {
		return err
	}
	if err = a.identify(x, b); err != nil || a.done {
		return err
	}
	if err = a.check(x, b); err != nil {
		return err
	}
	return a.checkSelection(x, b)
}

// checkSelection 核对解析前后批次范围及不可变组序。
func (a *applyRun) checkSelection(x *importSession, b *ent.HcmPerBatch) error {
	gs, err := x.groups(b)
	if err != nil {
		return err
	}
	if len(gs) != len(a.list) || gs.scope(b) != a.list.scope(a.b) {
		return roles.ErrConflict
	}
	// 正在恢复的命令只能接手尚未提交的选择。
	a.b = b
	if a.command != nil {
		return a.resume(gs)
	}
	return a.reserveNew(x, gs)
}

// resume 旧结果已存在的组不再进入提交循环。
func (a *applyRun) resume(gs groupList) error {
	for _, g := range gs {
		if g.State != "SELECTED" {
			continue
		}
		if _, err := perselect.Replay(a.command.RequestDigest, orgDigest(a.in), g.State); err != nil {
			return roles.ErrConflict
		}
		a.todo = append(a.todo, g)
	}
	return nil
}

// reserveNew 先核实全部组，任何冲突发生在首次写入之前。
func (a *applyRun) reserveNew(x *importSession, gs groupList) error {
	keys, err := perselect.Choose(gs.choices(), a.chosen)
	if err != nil {
		return roles.ErrConflict
	}
	proof, err := x.proofs(a.groups)
	if err != nil {
		return err
	}
	// 每一组都须通过冻结依据比对。
	if err = a.collect(gs, keys, proof); err != nil {
		return err
	}
	return a.mark(x, keys)
}

// collect 组键均已排序，服务端只接收独立的整组。
func (a *applyRun) collect(gs groupList, keys []string, proof applyProof) error {
	for _, g := range gs {
		if len(a.todo) >= len(keys) || keys[len(a.todo)] != g.GroupKey {
			continue
		}
		if !a.validProof(proof, g) {
			return roles.ErrConflict
		}
		// 不能静默跳过明确选中的组。
		a.todo = append(a.todo, g)
	}
	if len(a.todo) != len(keys) {
		return roles.ErrConflict
	}
	return nil
}

// validProof 位置和文件格式不参与来源判断。
func (a *applyRun) validProof(p applyProof, g *ent.HcmPerGroup) bool {
	data, ok := a.byKey[g.GroupKey]
	if !ok || data.Issue != "" {
		return false
	}
	sum, valid := p.seal(data)
	return valid && g.Digest == sum
}

// mark 批次、选择时间、命令和事件同一事务落地。
func (a *applyRun) mark(x *importSession, keys []string) error {
	b := a.b
	n, err := x.Tx.HcmPerGroup.Update().Where(hcmpergroup.BatchID(b.ID), hcmpergroup.State("ELIGIBLE"),
		hcmpergroup.GroupKeyIn(keys...)).SetState("SELECTED").SetSelectedAt(x.Now).SetUpdatedAt(x.Now).AddVersion(1).Save(x.ctx)
	if err != nil {
		return err
	}
	if n != len(keys) {
		return roles.ErrConflict
	}
	return a.lockSelection(x, keys)
}

// lockSelection 同一范围同时只允许一个批次执行。
func (a *applyRun) lockSelection(x *importSession, keys []string) error {
	b := a.b
	var err error
	a.b, err = x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(b.Version)).SetState("PROCESSING").
		SetLeaseUntil(x.Now.Add(2 * time.Minute)).SetUpdatedAt(x.Now).AddVersion(1).Save(x.ctx)
	if ent.IsConstraintError(err) {
		return roles.ErrConflict
	}
	// 受理后的命令和日志绑定同一版本。
	if err != nil {
		return err
	}
	a.command, err = x.record(a.requestFor(x), cycle(b.ID, a.b.Version), "ACCEPTED")
	if err != nil {
		return err
	}
	_, err = x.log(a.command, a.command.ResultRef, workLog{Before: b.Version, After: a.b.Version, Receipt: orgDigest(keys)})
	return err
}

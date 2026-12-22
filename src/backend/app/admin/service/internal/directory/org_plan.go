// 先核对批准动作及有效期，再使用 Holo 原目录入口保存同一节点。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgmapping"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"slices"
	"time"
)

// plan 既校验目标日，也校验将来所有已核准的父子关系与账套映射。
func (x *orgRequest) plan(ctx context.Context, a *api.OrgApproval) error {
	if !x.structuralChecks(ctx, a, x.revisionID) {
		return ErrConflict
	}
	before, err := orgperiod.At(x.rows, x.root, a.EffectiveOn)
	if err != nil {
		return ErrConflict
	}
	x.effective, err = orgclock.Start(a.EffectiveOn, x.zone)
	if err != nil {
		return ErrConflict
	}
	x.review = &api.OrgReview{Approval: a, GuardVersion: x.Guard, Scheduled: a.EffectiveOn > x.today, EffectiveAt: x.effective.Format(time.RFC3339)}
	x.previous = before[a.OrgId]
	if err = x.prepareNode(a); err != nil {
		return err
	}
	return x.simulate(ctx, before)
}

// simulate 在同一事务检查平台约束和全时间线。
func (x *orgRequest) simulate(ctx context.Context, before map[uint32]orgperiod.Node) error {
	if err := x.project(ctx, before); err != nil {
		return err
	}
	x.rows = append(x.rows, x.next)
	if orgperiod.Validate(x.rows, x.root) != nil {
		return ErrConflict
	}
	return x.impact(ctx, before)
}

// prepareNode 同日不覆盖，已停用不重开，已有更晚版本不允许穿插。
func (x *orgRequest) prepareNode(a *api.OrgApproval) error {
	x.next = orgperiod.Node{ID: a.OrgId, ParentID: a.ParentId, LeaderID: a.LeaderId, Kind: a.Kind, Brand: a.Brand, Name: a.Name, Code: a.Code, Status: "ON", From: a.EffectiveOn, MergeID: a.MergeId}
	if a.Action == "CREATE" {
		return nil
	}
	n := x.previous
	if n.ID == 0 || n.Status != "ON" || n.Code != a.Code || n.Kind != a.Kind || n.Until != "" || n.From >= a.EffectiveOn {
		return ErrConflict
	}
	// 改名或停用审批不能夹带变更上级或品牌。
	if a.Action == "MOVE" {
		if n.ParentID == a.ParentId || n.ID == x.root {
			return ErrConflict
		}
	} else if n.ParentID != a.ParentId || n.Brand != a.Brand {
		return ErrConflict
	}
	return x.endNode(a, n)
}

// endNode 停用和合并不能同时更名或更换负责人。
func (x *orgRequest) endNode(a *api.OrgApproval, n orgperiod.Node) error {
	if a.Action == "MERGE" || a.Action == "DISABLE" {
		if n.ID == x.root || a.Name != n.Name || n.LeaderID != a.LeaderId {
			return ErrConflict
		}
		if x.source.inUse(map[uint32]string{n.ID: a.EffectiveOn}) {
			return ErrInUse
		}
		x.next.Status = "OFF"
	}
	return x.closePeriod()
}

// closePeriod 历史列只允许补写原生效段的截止日。
func (x *orgRequest) closePeriod() error {
	for i, n := range x.rows {
		if n.ID == x.previous.ID && n.From == x.previous.From {
			x.rows[i].Until = x.next.From
			return nil
		}
	}
	return ErrConflict
}

// project 对已有节点的预约仅核验依赖，未来新增使用禁用占位保留原编号。
func (x *orgRequest) project(ctx context.Context, before map[uint32]orgperiod.Node) error {
	op := &x.cmd.op
	op.At = x.effective
	op.ID, op.Data = x.next.ID, orgItemAt(x.next)
	x.cmd.input.Id = op.ID
	op.Mask = []string{"name", "parentId", "status", "leaderId"}
	// 固定改隶仅修改父组织，不触碰负责人资料。
	if x.review.Approval.Action == "MOVE" && x.previous.LeaderID == x.next.LeaderID {
		op.Mask = op.Mask[:3]
	}
	if len(x.mask) > 0 {
		op.Mask = x.mask
	}
	// 预约按生效日父链检查，原目录的今天仍然隐藏未来占位。
	if x.review.Scheduled {
		return x.reserve(ctx, before)
	}
	id, err := saveOrgUnit(ctx, x.Tx, op)
	if err != nil {
		return err
	}
	x.next.ID = id
	return x.cmd.checkTreeChange(ctx, x.Tx)
}

// reserve 复用原 Holo 校验与主键分配，已存在的节点暂不修改。
func (x *orgRequest) reserve(ctx context.Context, before map[uint32]orgperiod.Node) error {
	op := &x.cmd.op
	tr := datedTree(before)
	row, err := tr.prepare(op)
	if err != nil {
		return err
	}
	if err = guardRoot(op, row, tr); err != nil {
		return err
	}
	if err = tr.linksAllowed(ctx, x.Tx, op, row); err != nil || op.ID != 0 {
		return err
	}
	// 预约新增只预留不可用的编号和路径。
	row.Status = "OFF"
	id, err := tr.create(ctx, x.Tx, op, row)
	if err != nil {
		return err
	}
	x.next.ID = id
	return x.Tx.OrgUnit.UpdateOneID(id).SetStartAt(x.effective).Exec(ctx)
}

// datedTree 将已验证的生效日视图转换为只读的原校验输入。
func datedTree(view map[uint32]orgperiod.Node) *orgTree {
	tr := &orgTree{nodes: map[uint32]*orgNode{}}
	for id, n := range view {
		tr.nodes[id] = &orgNode{DirectoryItem: orgItemAt(n)}
	}
	return tr
}

// impact 预览反映原路径、拟生效路径及参与核对的账套。
func (x *orgRequest) impact(ctx context.Context, before map[uint32]orgperiod.Node) error {
	after, err := orgperiod.At(x.rows, x.root, x.next.From)
	if err != nil {
		return ErrConflict
	}
	q := orgmapping.Query{TenantID: x.Actor.TenantID, Root: x.root, Zone: x.zone, At: x.Now, Rows: x.rows}
	count, err := orgmapping.Verify(ctx, x.Tx.Client(), q)
	if err != nil {
		return err
	}
	// 后代按原树计入，新增节点没有历史授权可以继承。
	x.affected = orgscope.Affected(before, after)
	x.review.Books = int32(count)
	x.review.Before = orgNames(before, x.next.ID)
	x.review.After = orgNames(after, x.next.ID)
	for id := range before {
		path, _ := orgperiod.Path(before, id)
		if id != x.next.ID && slices.Contains(path, x.next.ID) {
			x.review.Descendants++
		}
	}
	return nil
}

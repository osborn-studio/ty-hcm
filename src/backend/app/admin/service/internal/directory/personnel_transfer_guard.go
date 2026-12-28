// 调整组织或岗位时，锁内核查现有任职和两类已批待执行的接收承诺。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// personnelImpact 组织按整个分支匹配，岗位还需匹配原编码。
type personnelImpact struct {
	policy   *perstore.PolicyImpact // 仅政策发布限定公司、账套和期间，组织结构调整仍保护整个范围。
	tx       *ent.Tx                // 与目录修改共用事务
	tenant   int64                  // 企业锁范围，不局限于当前账套
	units    []int64                // 受影响的组织
	position string                 // 留空表示整个分支
}

// check 截止于变动日的历史段不再占用。
func (x personnelImpact) check(ctx context.Context, day string) error {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil || len(x.units) == 0 {
		return ErrConflict
	}
	q := x.tx.HcmPerSegment.Query().Where(s.TenantID(x.tenant), s.OrgIDIn(x.units...), s.ReplacedByIsNil(), s.Or(s.ValidUntilIsNil(), s.ValidUntilGT(at)))
	// 组织调整需查整个分支，岗位调整只查指定编码。
	if x.position != "" {
		q.Where(s.PositionKey(x.position))
	}
	// 仅任职引用叠加批准截止，岗位、原实占及预约仍须独立核对。
	if err = x.segmentUse(ctx, q, at); err != nil {
		return err
	}
	if err = x.scheduled(ctx, at); err != nil {
		return err
	}
	return x.promises(ctx)
}

// segmentUse 同一雇佣可有多个跨店引用，按工作批量读取名册的有效截止。
func (x personnelImpact) segmentUse(ctx context.Context, q *ent.HcmPerSegmentQuery, at time.Time) error {
	var ids []int64
	if err := q.Unique(true).Select(s.FieldEmploymentID).Scan(ctx, &ids); err != nil || len(ids) == 0 {
		return err
	}
	cuts, err := x.orgCuts(ctx, ids)
	if err != nil {
		return err
	}
	// 未批准、已取消或尚未到截止日的工作仍占用组织。
	for _, id := range ids {
		if cut, ok := cuts[id]; !ok || cut.Until.After(at) {
			return ErrInUse
		}
	}
	return nil
}

// orgCuts 按企业核实受影响的工作，复用名册读取的截止代次。
func (x personnelImpact) orgCuts(ctx context.Context, ids []int64) (map[int64]perstore.RosterCut, error) {
	rows, err := x.tx.HcmPerEmployment.Query().Where(j.TenantID(x.tenant), j.IDIn(ids...)).Select(j.FieldID, j.FieldTenantID, j.FieldEmploymentNo).All(ctx)
	if err != nil {
		return nil, err
	}
	// 缺少可核实的雇佣时不能忽略该引用。
	jobs := make(map[int64]*ent.HcmPerEmployment, len(rows))
	for _, row := range rows {
		jobs[row.ID] = row
	}
	return perstore.LoadExitSchedules(ctx, x.tx.Client(), x.tenant, jobs)
}

// promises 包含不预占名额的预约，永久终止和生效结果除外。
func (x personnelImpact) promises(ctx context.Context) error {
	var ids []int64
	err := x.tx.HcmExecution.Query().Where(e.TenantID(x.tenant), e.StateNotIn("APPLIED", "TERMINATED")).Select(e.FieldRevisionID).Scan(ctx, &ids)
	if err != nil || len(ids) == 0 {
		return err
	}
	rows, err := x.tx.HcmRevision.Query().Where(r.TenantID(x.tenant), r.IDIn(ids...), r.FormKeyIn("entry", "transfer", "secondment"), r.ApprovalState("APPROVED")).
		Select(r.FieldPayload, r.FieldFormKey, r.FieldBookID, r.FieldBusinessDate).All(ctx)
	if err != nil {
		return err
	}
	return x.checkRows(rows)
}

// checkRows 先一次性读取，再在内存中核对接收方。
func (x personnelImpact) checkRows(rows []*ent.HcmRevision) error {
	stores := map[string]bool{}
	for _, id := range x.units {
		stores[fmt.Sprint(id)] = true
	}
	for _, row := range rows {
		if err := x.match(row, stores); err != nil {
			return err
		}
	}
	return nil
}

// match 原店由实际任职保护，调动预约按接收店和岗位检查。
func (x personnelImpact) match(row *ent.HcmRevision, stores map[string]bool) error {
	var p approvalPayload
	if json.Unmarshal(row.Payload, &p) != nil || p.Data == nil {
		return ErrConflict
	}
	if x.policy != nil {
		return orgInUse(x.policyApplies(row, p, row.BusinessDate), nil)
	}
	store, position := p.Store, p.Data.GetPositionKey()
	// 调动单的主体是原店，需要单独读取接收店。
	if row.FormKey == "transfer" || row.FormKey == "secondment" {
		if p.Term == nil || p.Term.Target == nil {
			return ErrConflict
		}
		store, position = p.Term.Target.Store, p.Term.Target.Position
	}
	if store == "" || position == "" {
		return ErrConflict
	}
	return orgInUse(stores[store] && (x.position == "" || x.position == position), nil)
}

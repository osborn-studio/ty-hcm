// 只在合成库内登记受控任务。正式流程没有调度方，不能凭用途或企业编号办理。
package data

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
)

// seedJobs19 每份退钥和清扫任务均有对应的持久指令和独立业务键。
func seedJobs19(t *testing.T, ctx context.Context, db *ent.Client) {
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	now := time.Now().UTC()
	tx.User.Create().SetID(7).SetTenantID(1).SetUsername("synthetic").ExecX(ctx)
	tx.Membership.Create().SetID(3).SetTenantID(1).SetUserID(7).ExecX(ctx)
	tx.HcmAccountEpoch.Create().SetID(7).ExecX(ctx)
	tx.HcmPersonBinding.Create().SetID(9).SetUserID(7).SetPersonKey("synthetic").SetBoundAt(now).SetEvidenceRef("test").ExecX(ctx)
	// 同一份受控维护依据登记各个独立的效果键。
	rule := maintenanceRule19(ctx, tx, now)
	keys := []string{"ID/1", "ID/2", "TEMP/1", "SWEEP"}
	revisions := maintenanceRevisions19(ctx, tx, keys, rule)
	tx.HcmExecution.CreateBulk(executions19(tx, revisions, keys, now)...).ExecX(ctx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// maintenanceRule19 使用独立的维护修订，不引用测试用人员原件。
func maintenanceRule19(ctx context.Context, tx *ent.Tx, now time.Time) int64 {
	rule := tx.HcmFlowRule.Create().SetTenantID(1).SetBookID(2).SetBusinessCode("PER").SetCompanyKey("synthetic").
		SetRuleKey("maintenance").SetFormKey("maintenance").SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(time.Hour)).
		SetPublishedBy(7).SetPublishedAt(now).SetScopeSpec([]byte("{}")).SetNodes([]byte(`["maintenance"]`)).SaveX(ctx)
	return rule.ID
}

// maintenanceRevisions19 每个独立指令必须有自己的修订和受理号，批量登记。
func maintenanceRevisions19(ctx context.Context, tx *ent.Tx, keys []string, rule int64) []*ent.HcmRevision {
	var cases []*ent.HcmCaseCreate
	for i, key := range keys {
		cases = append(cases, tx.HcmCase.Create().SetID(1000+int64(i)).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey(key))
	}
	now := time.Now().UTC()
	var revisions []*ent.HcmRevisionCreate
	for _, c := range tx.HcmCase.CreateBulk(cases...).SaveX(ctx) {
		revisions = append(revisions, tx.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(c.ID).SetRevisionNo(1).SetOwnerMemberID(3).
			SetOwnerBindingID(9).SetFormKey("maintenance").SetFormVersion("v1").SetPayload([]byte("{}")).SetFlowRuleID(rule).
			SetSnapshot([]byte("{}")).SetSubmitterBindingID(9).SetSubmittedAt(now).SetAcceptNo(c.ObjectKey).SetApprovalState("APPROVED").SetDecidedAt(now))
	}
	return tx.HcmRevision.CreateBulk(revisions...).SaveX(ctx)
}

// executions19 合成指令只匹配指定的动作与版本。
func executions19(tx *ent.Tx, revisions []*ent.HcmRevision, keys []string, now time.Time) []*ent.HcmExecutionCreate {
	var rows []*ent.HcmExecutionCreate
	for i, key := range keys {
		rows = append(rows, tx.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(revisions[i].ID).SetInitiatorBindingID(9).
			SetOwnerMemberID(3).SetInstructionKey(key).SetExecutorKey("synthetic").SetHandlerCode("PER_TEST_MAINTAIN").
			SetEffectKey(key).SetInputDigest(sumText([]byte(key))).SetDueAt(now).SetState("READY"))
	}
	return rows
}

// jobs19 对本轮专库的临时文件用同一把锁。
func jobs19() MaterialJobs {
	return MaterialJobs{
		WithParts: func(c context.Context, _ int64, run func(context.Context) error) error {
			parts19.Lock()
			defer parts19.Unlock()
			return run(c)
		},
		Retire: func(c context.Context, tx *ent.Tx, k KeyEdition) (*ent.HcmExecution, error) {
			return scheduled19(c, tx, k.Tenant, fmt.Sprintf("%s/%d", k.Item, k.Version))
		},
		Sweep: func(c context.Context, tx *ent.Tx, tenant int64) (*ent.HcmExecution, error) {
			return scheduled19(c, tx, tenant, "SWEEP")
		},
	}
}

// parts19 模拟调度器在数据库事务外持有的存储互斥。
var parts19 sync.Mutex

// scheduled19 核准本次清单和处理状态。
func scheduled19(c context.Context, tx *ent.Tx, tenant int64, key string) (*ent.HcmExecution, error) {
	return tx.HcmExecution.Query().Where(e.TenantID(tenant), e.HandlerCode("PER_TEST_MAINTAIN"), e.EffectKey(key), e.State("READY"), e.InputDigest(sumText([]byte(key)))).Only(c)
}

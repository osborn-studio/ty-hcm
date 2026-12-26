// 核准必须原子发布实际事实，不允许仅翻转政策行的状态。
package migrations

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// lock11 锁期和生效时刻互不替代。
func lock11(rev int64, day string) perstore.PolicyDraft {
	v := draftPolicy11("APPROVAL", "LOCK", `"businessCode":"PER","activatedAt":"2028-01-02T00:00:00Z"`, rev)
	v.From = day
	return v
}

// TestPER0011LockPublication 首版、续版和交叠冲突均在同一事务发布。
func TestPER0011LockPublication(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, lock11(1, "2028-01-01"))
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, lock11(2, "2028-03-01"))
	b.Previous = a.ID
	checkOK(t, o.decide11(t, 2, b))
	requireRollbackRows9(t, o.db, `SELECT valid_until='2028-03-01' AND version=2 FROM hcm_per_period_lock WHERE policy_id=$1`, a.ID)
	requireRollbackRows9(t, o.db, `SELECT valid_until IS NULL AND business_code='PER' AND book_id=1
 AND activated_at='2028-01-02 00:00Z' FROM hcm_per_period_lock WHERE policy_id=$1`, b.ID)
	// 另一个键在政策层不冲突，实际发布时同账同业务仍须回滚。
	other := lock11(1, "2028-04-01")
	other.Key = "other-lock"
	o.reject11(t, 2, o.draft11(t, other))
	checkOK(t, Apply(t.Context(), o.db))
}

// TestPER0011PublicationRollback 在旧版收口后模拟关联写入失败，必须连同前版和核准记录全部回滚。
func TestPER0011PublicationRollback(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, lock11(1, "2028-01-01"))
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, lock11(2, "2028-03-01"))
	b.Previous = a.ID
	mustExec(t, o.db, `ALTER TABLE hcm_per_period_lock ADD CONSTRAINT test11_window CHECK(valid_from<'2028-03-01')`)
	o.reject11(t, 2, b)
	requireRollbackRows9(t, o.db, `SELECT valid_until IS NULL AND closed_by IS NULL FROM hcm_per_policy WHERE id=$1`, a.ID)
	requireRollbackRows9(t, o.db, `SELECT valid_until IS NULL AND version=1 FROM hcm_per_period_lock WHERE policy_id=$1`, a.ID)
	requireRollbackRows9(t, o.db, `SELECT state='REQUESTED' AND checker_binding_id IS NULL FROM hcm_per_policy WHERE id=$1`, b.ID)
}

// post11 引用组织原版和同一企业岗位。名册版号与本次签认修订一致。
func (o office11) post11(t *testing.T) perstore.PolicyDraft {
	t.Helper()
	mustExec(t, o.db, `INSERT INTO sys_positions(id,tenant_id,name,code,status,org_unit_id) VALUES(12,1,'甲','P12','ON',12)`)
	var id int64
	checkOK(t, o.db.QueryRow(`SELECT id FROM hcm_org_version WHERE tenant_id=1 AND org_id=12`).Scan(&id))
	return draftPolicy11("APPROVAL", "POST", fmt.Sprintf(`"orgVersionId":%d,"positionKey":"P12","employerKey":"E1",
 "departmentId":12,"quotaKey":"Q12","positionId":12,"locationKey":"W12","rosterRevision":1`, id), 1)
}

// capacity11 后版沿用原名册的额度键，不使用创单账套分池。
func capacity11(post, rev, limit int64) perstore.PolicyDraft {
	v := draftPolicy11("APPROVAL", "CAPACITY", fmt.Sprintf(`"positionKey":"P12","postId":%d,"quotaKey":"Q12","rosterRevision":1,"limit":%d`, post, limit), rev)
	if rev > 1 {
		v.From = "2028-03-01"
	}
	return v
}

// TestPER0011CapacityPublish 真实预占即使只占一个高号，减编时也不能擅自改挂空闲低号。
func TestPER0011CapacityPublish(t *testing.T) {
	o := setup11(t)
	p := o.draft11(t, o.post11(t))
	checkOK(t, o.decide11(t, 2, p))
	var post int64
	checkOK(t, o.db.QueryRow(`SELECT id FROM hcm_per_post_version WHERE policy_id=$1 AND position_key='P12'`, p.ID).Scan(&post))
	a := o.draft11(t, capacity11(post, 1, 3))
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, capacity11(post, 2, 2))
	b.Previous = a.ID
	// 准备后、核准前插入高号预留。
	checkOK(t, execPER0004(t, o.db, perInsertSeat, 101, 1, 1, 1, "S12", "Q12", "U3", "O12", "SH12", "1", "HELD", "2028-04-01", nil))
	o.reject11(t, 2, b)
	requireRollbackRows9(t, o.db, `SELECT limit_count=3 AND valid_until IS NULL FROM hcm_per_capacity WHERE policy_id=$1`, a.ID)
	mustExec(t, o.db, `UPDATE hcm_per_seat SET state='RELEASED',release_ref='withdraw',released_at=now(),version=version+1 WHERE id=101`)
	checkOK(t, o.decide11(t, 2, b))
	requireRollbackRows9(t, o.db, `SELECT limit_count=2 AND valid_from='2028-03-01' FROM hcm_per_capacity WHERE policy_id=$1`, b.ID)
}

// TestPER0011PostRecheck 不能把准备时的岗位和有效区间当成核准时的事实。
func TestPER0011PostRecheck(t *testing.T) {
	o := setup11(t)
	p := o.draft11(t, o.post11(t))
	mustExec(t, o.db, `UPDATE sys_positions SET status='OFF' WHERE id=12`)
	o.reject11(t, 2, p)
	mustExec(t, o.db, `UPDATE sys_positions SET status='ON' WHERE id=12`)
	checkOK(t, o.decide11(t, 2, p))
	bad := o.draft11(t, capacity11(999, 1, 2))
	o.reject11(t, 2, bad)
}

// TestPER0011OtherPolicy 核算、启用和比对分别使用自己的必填项。
func TestPER0011OtherPolicy(t *testing.T) {
	o := setup11(t)
	for _, draft := range []perstore.PolicyDraft{
		draftPolicy11("APPROVAL", "PAYROLL", `"group":"G1","payor":"C1","unit":"CNY","currency":"CNY","responsibilityVersion":7`, 1),
		draftPolicy11("APPROVAL", "ENABLE", `"employerKey":"E1","enabledFrom":"2028-01-01"`, 1),
		draftPolicy11("MATCH", "CARD", `"type":"ID","normalization":"V1","markerVersion":5`, 1),
	} {
		d := o.draft11(t, draft)
		checkOK(t, o.decide11(t, 2, d))
		o.read11(t, perstore.PolicyRead{Kind: d.Kind, Key: d.Key}, d.ID)
	}
}

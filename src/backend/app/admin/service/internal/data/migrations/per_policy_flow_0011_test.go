// 固定审批的真实发布、重叠和人员资格在同一次企业事务内核查。
package migrations

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// route11 两步的正式指派由有效角色决定，不能把核准账号作为默认处理人。
func route11(rev int64) perstore.PolicyDraft {
	d := draftPolicy11("APPROVAL", "APPROVAL", `"formKey":"transfer","objectId":"org:12","steps":[
 {"step":1,"qualification":"review","mode":"ROLE","roleId":1},{"step":2,"qualification":"approve","mode":"PERSON","personKey":"B"}]`, rev)
	if rev > 1 {
		d.From = "2028-03-01"
	}
	return d
}

// TestPER0011FlowPublication 缺真实授权回调时不能签发，重试按同一起草版核对。
func TestPER0011FlowPublication(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, route11(1))
	o.reject11(t, 2, a)
	o.routeDecision(t, a)
	b := o.draft11(t, route11(2))
	b.Previous = a.ID
	o.routeDecision(t, b)
	// 旧原件只收短窗口，原节点、角色和原号均保留。
	requireRollbackRows9(t, o.db, `SELECT count(*)=1 FROM hcm_flow_rule WHERE book_id=1 AND business_code='PER'
 AND rule_key=$1 AND form_key='transfer' AND revision_no=1 AND valid_until='2028-03-01 00:00Z'
 AND nodes->0->>'Mode'='ROLE' AND nodes->1->>'PersonKey'='B'`, a.Key)
	requireRollbackRows9(t, o.db, `SELECT count(*)=1 FROM hcm_flow_rule WHERE rule_key=$1 AND revision_no=2
 AND valid_from='2028-03-01 00:00Z' AND published_by=2 AND scope_spec='["org:12"]'::jsonb`, a.Key)
}

// routeDecision 位置和资格由锁内团队判定，测试替身也必须核实完整输入。
func (o office11) routeDecision(t *testing.T, d perstore.PolicyDecision) {
	t.Helper()
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	s := person11(2)
	// 按锁内看到的两级原节点核对角色及指派。
	s.Qualify = func(q perstore.PolicyRoute) bool {
		return q.Form == "transfer" && q.Object == "org:12" && q.Org == 12 && q.Company == "company-a" && q.Key == d.Key &&
			len(q.Steps) == 2 && q.Steps[0].Action == "review" && q.Steps[1].PersonKey == "B"
	}
	_, err = s.Decide(o.ctx, tx, d)
	if err != nil {
		checkOK(t, tx.Rollback())
		t.Fatal(err)
	}
	checkOK(t, tx.Commit())
}

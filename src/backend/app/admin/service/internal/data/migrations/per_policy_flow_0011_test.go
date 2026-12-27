// 固定审批的真实发布、重叠和人员资格在同一次企业事务内核查。
package migrations

import (
	"bytes"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// route11 两步的正式指派由有效角色决定，不能把核准账号作为默认处理人。
func route11(rev int64) perstore.PolicyDraft {
	d := draftPolicy11("APPROVAL", "APPROVAL", `"formKey":"transfer","objectId":"org:12","steps":[
 {"step":1,"qualification":"receive","mode":"ROLE","roleId":1},{"step":2,"qualification":"approve","mode":"PERSON","personKey":"B"}]`, rev)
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
 AND nodes->0->>'Action'='receive' AND nodes->0->>'Code'='receive' AND nodes->1->>'Action'='approve'
 AND nodes->0->>'Mode'='ROLE' AND nodes->1->>'PersonKey'='B'`, a.Key)
	requireRollbackRows9(t, o.db, `SELECT count(*)=1 FROM hcm_flow_rule WHERE rule_key=$1 AND revision_no=2
 AND nodes->0->>'Action'='receive' AND nodes->0->>'Code'='receive'
 AND valid_from='2028-03-01 00:00Z' AND published_by=2 AND scope_spec='["org:12"]'::jsonb`, a.Key)
}

// TestPER0011ReviewRejected 旧复核节点只用于已冻结的在途单，不接受相同节点的新配置。
func TestPER0011ReviewRejected(t *testing.T) {
	o := setup11(t)
	d := route11(1)
	d.Spec = bytes.Replace(d.Spec, []byte(`"receive"`), []byte(`"review"`), 1)
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	v, err := person11(1).Draft(o.ctx, tx, d)
	checkOK(t, tx.Rollback())
	if v != nil || !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("错误接受旧的分级复核规则", err)
	}
	requireRollbackRows9(t, o.db, `SELECT count(*)=0 FROM hcm_flow_rule WHERE rule_key=$1`, d.Key)
}

// routeDecision 位置和资格由锁内团队判定，测试替身也必须核实完整输入。
func (o office11) routeDecision(t *testing.T, d perstore.PolicyDecision) {
	t.Helper()
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	s := person11(2)
	// 此替身只核节点。真实目录核验见 server.TestPER0011TransferRoster、TransferMissing 和 WrongTransferGrant。
	s.Qualify = func(q perstore.PolicyRoute) bool {
		return q.Form == "transfer" && q.Object == "org:12" && q.Org == 12 && q.Company == "company-a" && q.Key == d.Key &&
			len(q.Steps) == 2 && q.Steps[0].Action == "receive" && q.Steps[0].RoleID == 1 && q.Steps[1].PersonKey == "B"
	}
	_, err = s.Decide(o.ctx, tx, d)
	if err != nil {
		checkOK(t, tx.Rollback())
		t.Fatal(err)
	}
	checkOK(t, tx.Commit())
}

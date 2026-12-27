// 版本选择不允许用最新值填补断档。旧资料必须按批准原号和冻结修订回查。
package migrations

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// draftPolicy11 在同一核准范围内试验不同类别。
func draftPolicy11(kind, subtype, extra string, revision int64) perstore.PolicyDraft {
	body := fmt.Sprintf(`{"schemaVersion":1,"subtype":"%s","companyKey":"company-a","bookScope":[1],"orgScope":[12],
 "zone":"UTC","business":"PER","basis":"basis-a",%s}`, subtype, extra)
	return perstore.PolicyDraft{Kind: kind, Key: "key-" + subtype, Revision: revision, From: "2028-01-01", Proof: "source", Spec: []byte(body)}
}

// template11 模板被登记采用后不再允许同日起换版。
func template11(rev int64) perstore.PolicyDraft {
	return draftPolicy11("TEMPLATE", "ENTRY", `"columns":["name","company"],"checkVersion":1,"signature":"`+strings.Repeat("a", 64)+`"`, rev)
}

// TestPER0011PolicyUse 从实际模板引用判断是否用过，不能用无引用的确认或拒绝事件替代。
func TestPER0011PolicyUse(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, template11(1))
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, template11(2))
	b.Previous = a.ID
	o.reject11(t, 2, b)
	b.Void = true
	checkOK(t, o.decide11(t, 2, b))
	// 在待核期间发生的采用也必须核实。
	c := o.draft11(t, template11(3))
	c.Previous, c.Void = b.ID, true
	seed0004Memberships(t, o.db)
	checkOK(t, execPER0004(t, o.db, per0004RegistrationInsert, 12, 1, "reg", "sub", 1, 1, seatDigest9, 1, "ACCEPTED"))
	checkOK(t, execPER0004(t, o.db, `UPDATE hcm_per_registration SET template_id=$1 WHERE id=12`, b.ID))
	o.reject11(t, 2, c)
	requireRollbackRows9(t, o.db, `SELECT state='VOIDED' FROM hcm_per_policy WHERE id=$1`, a.ID)
}

// TestPER0011RuleDecision 不能偷换已查看的内容。拒绝不更改生效前版，待核与拒绝均不进入择期。
func TestPER0011RuleDecision(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, template11(1))
	wrong := a
	wrong.Digest = strings.Repeat("e", 64)
	o.reject11(t, 2, wrong)
	o.read11(t, perstore.PolicyRead{Kind: a.Kind, Key: a.Key}, 0)
	checkOK(t, o.decide11(t, 2, a))
	b := o.draft11(t, template11(2))
	b.Previous, b.Decline = a.ID, true
	checkOK(t, o.decide11(t, 2, b))
	o.read11(t, perstore.PolicyRead{Kind: a.Kind, Key: a.Key}, a.ID)
	requireRollbackRows9(t, o.db, `SELECT state='DECLINED' AND checker_binding_id=2 FROM hcm_per_policy WHERE id=$1`, b.ID)
}

// read11 确认拒绝时不能同时取得先前读到的版本。
func (o office11) read11(t *testing.T, q perstore.PolicyRead, want int64) {
	t.Helper()
	lookup := perstore.Lookup{Tenant: 1, Book: 1, Store: "12", Day: time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)}
	row, err := lookup.PolicyAt(o.ctx, o.client, q)
	// 失败时结果必须同时为空。
	if want == 0 {
		if row != nil || err == nil {
			t.Fatal("未核版本仍可用")
		}
		return
	}
	checkOK(t, err)
	if row == nil || row.ID != want {
		t.Fatal("未取得指定版本")
	}
}

// TestPER0011PolicyFrozen 老数据由恢复事务装入。旧读不能前后借版、跨键或借另一份摘要。
func TestPER0011PolicyFrozen(t *testing.T) {
	o := setup11(t)
	raw := `{"template":1}`
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	tx := recoveryTx9(t, o.db)
	seatWrite9(t, tx, `INSERT INTO hcm_per_policy(tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state)
 VALUES(1,91,'TEMPLATE','old',3,$1,'source',$2,'2028-01-01','LEGACY')`, raw, sum)
	checkOK(t, tx.Commit())
	old := perstore.PolicyRead{Kind: "TEMPLATE", Key: "old", ID: 91, Revision: 3, Digest: sum}
	o.read11(t, old, 91)
	// 旧读必须与具体引用完全一致，新写不得推定核准。
	o.read11(t, perstore.PolicyRead{Kind: old.Kind, Key: old.Key}, 0)
	rejectWrongRef11(t, o, old)
}

// rejectWrongRef11 分别只改一项，避免多个错误掩盖漏查。
func rejectWrongRef11(t *testing.T, o office11, old perstore.PolicyRead) {
	t.Helper()
	wrong := old
	wrong.ID++
	o.read11(t, wrong, 0)
	wrong = old
	wrong.Revision++
	o.read11(t, wrong, 0)
	wrong = old
	wrong.Digest = strings.Repeat("e", 64)
	o.read11(t, wrong, 0)
}

// TestPER0011PolicyBinding 换绑后即使账号不同也不能以原自然人复核。
func TestPER0011PolicyBinding(t *testing.T) {
	o := setup11(t)
	a := o.draft11(t, template11(1))
	mustExec(t, o.db, `UPDATE hcm_person_binding SET ended_at='2027-12-30 00:00Z' WHERE id IN (1,2);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at) VALUES(3,2,'A','alias','2028-01-01 00:00Z')`)
	o.reject11(t, 2, a)
	// 同一个自然人在新账号的新绑定也不能复核原件。
	reviewer := person11(2)
	reviewer.Binding = 3
	tx, err := o.client.Tx(o.ctx)
	checkOK(t, err)
	_, err = reviewer.Decide(o.ctx, tx, a)
	checkOK(t, tx.Rollback())
	if err == nil {
		t.Fatal("同一自然人换账号可以自核")
	}
}

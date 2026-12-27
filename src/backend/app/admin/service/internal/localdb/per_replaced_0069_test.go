//go:build perload

// 同一有效日内保留已替代的旧状态，列表与详情必须只使用更正单核准的状态。
package localdb

import "testing"

// correction69 对第一人的原单建独立更正修订，旧状态仍属原修订，保留其原日期区间。
const correction69 = `
INSERT INTO hcm_case(id,tenant_id,book_id,business_code,object_key,company_key,correction_of_id)
VALUES (7,1,1,'PER','SYN-CORRECT-1','SYN-CO',1);
INSERT INTO hcm_revision
(id,tenant_id,book_id,case_id,revision_no,owner_member_id,owner_binding_id,form_key,form_version,payload,
 subject_key,business_date,approval_state,submitted_at,snapshot,flow_rule_id,submitter_binding_id,accept_no,decided_at)
VALUES (7,1,1,7,1,1,1,'entry','v1','{}','SYN-P-1','2028-02-29','APPROVED','2028-02-28 00:00Z',
 '{"synthetic":true}',1,1,'SYN-CORRECT-1','2028-02-29 00:00Z');
UPDATE hcm_per_term SET replaced_by=7 WHERE tenant_id=1 AND employment_id=1 AND axis='STATUS';
INSERT INTO hcm_per_term(tenant_id,origin_book_id,revision_id,employment_id,axis,value_key,proof_ref,valid_from)
VALUES (1,1,7,1,'STATUS','PROBATION','SYN-CORRECT-1',date '2028-02-29'-400);`

// corrected69 使用隔离小样本，确认更新未删改原值。
func corrected69(t *testing.T) probe69 {
	t.Helper()
	p, _ := prepare69(t, loadScale69(false))
	ctx, db := t.Context(), p.d.db
	if _, err := db.ExecContext(ctx, correction69); err != nil {
		t.Fatal(err)
	}
	var old int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM hcm_per_term WHERE tenant_id=1 AND employment_id=1
 AND axis='STATUS' AND value_key='REGULAR' AND replaced_by=7`).Scan(&old); err != nil || old != 1 {
		t.Fatal("原记录未保留", old, err)
	}
	return p
}

// TestPER0069Replaced 单独验证历史确实存在，再逐行检查读口，避免 QueryRow 隐去多余的行。
func TestPER0069Replaced(t *testing.T) {
	p := corrected69(t)
	ctx, db := t.Context(), p.d.db
	// 列表与详情共享真实查询，当前一份雇佣只能匹配一个状态。
	rows, err := db.QueryContext(ctx, current69+" AND e.id=$2", day69, 1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store69(rows)
	if err != nil || len(got) != 1 || got[0].Fields["status"] != "PROBATION" {
		t.Fatal("当前状态混入替代前的记录", len(got), err)
	}
	if p.list(ctx, 0) != nil || p.detail(ctx, 0) != nil {
		t.Fatal("更正后名册和详情不一致")
	}
}

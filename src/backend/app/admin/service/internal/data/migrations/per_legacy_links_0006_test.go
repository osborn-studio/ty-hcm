// 验证扩展期的旧表新增引用，不抢先替换既有触发器。
package migrations

import "testing"

// TestPER0006LegacyReferences 旧版可以没有后继，补写时必须能在同一企业回查。
func TestPER0006LegacyReferences(t *testing.T) {
	db := periodTrialDB6(t)
	const policy = `UPDATE hcm_per_policy SET closed_by=$1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, policy, 900, 81), "23503")
	const binding = `UPDATE hcm_per_policy SET maker_binding_id=$1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, binding, 900, 81), "23503")
	// 真实目录确认列组有序，禁止仅按全局主键引用他企数据。
	const query = `SELECT count(*)=5 FROM pg_constraint c WHERE connamespace=current_schema()::regnamespace
 AND contype='f' AND convalidated AND confdeltype='a' AND conname IN (
 'fk_per_segment_supervisor','fk_per_segment_department','fk_per_seat_successor','fk_per_policy_closed','fk_per_segment_exemption')
 AND cardinality(conkey)=2 AND cardinality(confkey)=2`
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&ok))
	// 防止只装入主键引用。
	if !ok {
		t.Fatal("旧表未完整限定企业前缀")
	}
}

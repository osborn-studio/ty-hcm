// 以四种邻接关系分别检验五种政策状态的六类操作及需要原子提交的相反顺序。
package migrations

import (
	"database/sql"
	"fmt"
	"testing"
)

// 四组业务键分别为无邻版、仅前、仅后、前后都有。第二套空槽供新建操作使用。
const matrixRows9 = `WITH cases AS (
 SELECT (1000+10*(i*4+j)+k)::bigint base,states[i+1] AS focus,
  j IN (1,3) AS earlier,j IN (2,3) AS later,
  k=0 AND states[i+1] IN ('LEGACY','CONFIRMED','VOIDED') AS live,k=0 AS filled
 FROM (SELECT ARRAY['LEGACY','REQUESTED','CONFIRMED','DECLINED','VOIDED'] states) names,
 generate_series(0,4) i,generate_series(0,3) j,unnest(ARRAY[0,1000]) k
), history AS (
 -- 前件指向首次取得资格的版本，兼容旧版之间只有连续日期。
 SELECT base,1 n,CASE WHEN live AND focus='LEGACY' THEN 'LEGACY' ELSE 'CONFIRMED' END AS state,
  date '2028-01-01' start_day,CASE WHEN live THEN date '2028-02-01' WHEN later THEN date '2028-03-01' END end_day,
  CASE WHEN live AND focus<>'LEGACY' THEN 3 WHEN NOT live AND later THEN 6 END following FROM cases WHERE earlier
 UNION ALL
 SELECT base,3,focus,'2028-02-01',CASE WHEN later AND focus IN ('LEGACY','CONFIRMED') THEN date '2028-03-01' END,
  CASE WHEN later AND focus IN ('LEGACY','CONFIRMED') THEN 6 END FROM cases WHERE filled
 UNION ALL
 -- 作废焦点由同日起的更高版本接续。
 SELECT base,4,'CONFIRMED','2028-02-01',CASE WHEN later THEN date '2028-03-01' END,
  CASE WHEN later THEN 6 END FROM cases WHERE filled AND focus='VOIDED'
 UNION ALL
 SELECT base,6,'CONFIRMED','2028-03-01',NULL,NULL FROM cases WHERE later
)
INSERT INTO hcm_per_policy(tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,valid_until,
 state,version,closed_by,maker_binding_id,checker_binding_id,decision_at,voided_at)
SELECT 1,base+n,'NUMBER','M-'||base,n,'{"width":6}','basis',$1,start_day,end_day,state,
 CASE WHEN state IN ('LEGACY','REQUESTED') THEN 1 WHEN state='VOIDED' THEN 3 ELSE 2 END+(following IS NOT NULL)::int,
 base+following,CASE WHEN state<>'LEGACY' THEN 1 END,CASE WHEN state NOT IN ('LEGACY','REQUESTED') THEN 2 END,
 CASE WHEN state NOT IN ('LEGACY','REQUESTED') THEN now() END,CASE WHEN state='VOIDED' THEN now() END FROM history`

// matrixCell9 固定焦点版本及其有效前后件，排除拒绝、待核和同日起作废件。
type matrixCell9 struct {
	base    int    // 每一组十个编号，焦点为第三号。
	state   string // 既有状态或尝试直接新建的状态。
	earlier bool   // 有更早生效的版本。
	later   bool   // 有更晚生效的版本。
}

// TestPER0009PolicyMatrix 一次装入全部合成历史，先由真实重启核对合法性。
func TestPER0009PolicyMatrix(t *testing.T) {
	db := orgDB(t)
	seedPERRevisions(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, matrixRows9, seatDigest9)
	checkOK(t, tx.Commit())
	checkOK(t, Apply(t.Context(), db))
	// 表驱动子测试只枚举输入，每项使用独立回滚事务。
	for i, state := range []string{"LEGACY", "REQUESTED", "CONFIRMED", "DECLINED", "VOIDED"} {
		for j, label := range []string{"无邻版", "仅前", "仅后", "前后"} {
			cell := matrixCell9{1000 + 10*(i*4+j), state, j%2 == 1, j >= 2}
			t.Run(state+"/"+label, func(t *testing.T) { cell.run(t, db) })
		}
	}
}

// run 每个格子分别检查成功和指定的业务拒绝，收口、作废另测颠倒顺序及后继被拒。
func (c matrixCell9) run(t *testing.T, db *sql.DB) {
	for _, action := range []string{"新建", "核准", "拒绝", "采用", "收口", "作废"} {
		t.Run(action, func(t *testing.T) {
			tx := seatTx9(t, db)
			err := c.change(t, tx, action)
			c.expect(t, tx, action, err)
		})
	}
	// 已有后版的十格同时保留旧计数器写入路径，单独检查新增的提交边界。
	if c.later {
		t.Run("活动计数器", func(t *testing.T) { c.closedCounter(t, db) })
	}
	// 只有前版确实具备换版资格时才可能核验第二步。
	for _, action := range []string{"收口", "作废"} {
		if c.allowed(action) {
			t.Run(action+"逆序", func(t *testing.T) { c.reverse(t, db, action) })
			t.Run(action+"后拒绝", func(t *testing.T) { c.decline(t, db, action) })
		}
	}
}

// allowed 按设计单独列出各动作的成功条件，核准指未预先收口的单次动作。
func (c matrixCell9) allowed(action string) bool {
	switch action {
	case "新建", "拒绝":
		return c.state == "REQUESTED"
	case "核准":
		return c.state == "REQUESTED" && !c.earlier && !c.later
	case "采用":
		return c.state == "CONFIRMED"
	// 已有后版时，不允许再次收口或作废已经收口的版本。
	case "收口":
		return !c.later && (c.state == "CONFIRMED" || c.state == "LEGACY")
	case "作废":
		return !c.later && c.state == "CONFIRMED"
	}
	return false
}

// matrixRequest9 直接插入指定状态，仅提供正常待核所需字段。
const matrixRequest9 = `INSERT INTO hcm_per_policy
 (tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state,maker_binding_id)
 VALUES(1,$1::bigint+$2::bigint,'NUMBER','M-'||$1::bigint,$2,'{"width":6}','basis',$3,$4,$5,1)`

// change 单步与完整换版分别进入正式触发器，不直接调用实现函数。
func (c matrixCell9) change(t *testing.T, tx *sql.Tx, action string) error {
	switch action {
	case "新建":
		return matrixWrite9(t, tx, matrixRequest9, c.base+1000, 3, seatDigest9, "2028-02-01", c.state)
	case "核准":
		return matrixWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-01-01", 1, c.base+3, c.state)
	case "拒绝":
		return matrixWrite9(t, tx, perConfirm0009, "DECLINED", 2, "2028-01-01", 1, c.base+3, c.state)
	case "采用":
		return c.adopt(t, tx)
	}
	// 只有原操作成功才尝试核准后继。
	if err := c.beginChange(t, tx, action); err != nil {
		return err
	}
	return matrixWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-01-01", 1, c.base+8, "REQUESTED")
}

// matrixCounter9 引用当前格的政策，实际产生一条活动计数器。
const matrixCounter9 = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,$1,$2,1,$1)`

// closedCounter 已核准的旧版可通过原采用检查，提交时不能再有活动计数器。
func (c matrixCell9) closedCounter(t *testing.T, db *sql.DB) {
	tx := seatTx9(t, db)
	err := matrixWrite9(t, tx, matrixCounter9, c.base+3, fmt.Sprintf("M-%d", c.base))
	if c.state == "CONFIRMED" {
		checkOK(t, err)
		checkGuardError9(t, tx.Commit(), "23514", "ck_per_counter_current")
		return
	}
	checkOK(t, tx.Rollback())
	requirePER0004SQLState(t, err, "23514")
}

// adopt 历史号段可引用原版，但活动计数器只能指向尚未收口的规则。
func (c matrixCell9) adopt(t *testing.T, tx *sql.Tx) error {
	key := fmt.Sprintf("M-%d", c.base)
	if !c.later {
		return matrixWrite9(t, tx, matrixCounter9, c.base+3, key)
	}
	seatWrite9(t, tx, matrixCounter9, c.base+6, key)
	return matrixWrite9(t, tx, per0006SeriesInsert, c.base+3, 1, c.base+6, c.base+3, 1)
}

// matrixWrite9 确保成功路径命中一行，避免 WHERE 未命中的假通过。
func matrixWrite9(t *testing.T, tx *sql.Tx, query string, args ...any) error {
	t.Helper()
	result, err := tx.ExecContext(t.Context(), query, args...)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	checkOK(t, err)
	if rows != 1 {
		t.Fatalf("政策动作影响 %d 行", rows)
	}
	return nil
}

// expect 显式触发提交期约束，随后回滚保证所有格子的起点相同。
func (c matrixCell9) expect(t *testing.T, tx *sql.Tx, action string, err error) {
	t.Helper()
	if err == nil {
		_, err = tx.ExecContext(t.Context(), "SET CONSTRAINTS ALL IMMEDIATE")
	}
	checkOK(t, tx.Rollback())
	if c.allowed(action) {
		checkOK(t, err)
	} else {
		requirePER0004SQLState(t, err, "23514")
	}
}

// pending 只允许一份待核。已是待核的焦点在自身状态检查时就应拒绝收口和作废。
func (c matrixCell9) pending(t *testing.T, tx *sql.Tx, action string) {
	t.Helper()
	if c.state == "REQUESTED" {
		return
	}
	day := "2028-04-01"
	if action == "作废" {
		day = "2028-02-01"
	}
	seatWrite9(t, tx, matrixRequest9, c.base, 8, seatDigest9, day, "REQUESTED")
}

// beginChange 先登记换版动作，后继仍保持待核。
func (c matrixCell9) beginChange(t *testing.T, tx *sql.Tx, action string) error {
	c.pending(t, tx, action)
	if action == "收口" {
		return matrixWrite9(t, tx, closePolicy9, "2028-04-01", c.base+8, 1, c.base+3)
	}
	return matrixWrite9(t, tx, perVoid0009, "VOIDED", "2028-02-03", 1, c.base+3)
}

// reverse 先核准后继违反先收口或作废的顺序，必须当场拒绝。
func (c matrixCell9) reverse(t *testing.T, db *sql.DB, action string) {
	tx := seatTx9(t, db)
	c.pending(t, tx, action)
	err := matrixWrite9(t, tx, perConfirm0009, "CONFIRMED", 2, "2028-01-01", 1, c.base+8, "REQUESTED")
	checkOK(t, tx.Rollback())
	requirePER0004SQLState(t, err, "23514")
}

// decline 后继拒绝不能使前版的收口或作废独立提交。
func (c matrixCell9) decline(t *testing.T, db *sql.DB, action string) {
	tx := seatTx9(t, db)
	checkOK(t, c.beginChange(t, tx, action))
	seatWrite9(t, tx, perConfirm0009, "DECLINED", 2, "2028-01-01", 1, c.base+8, "REQUESTED")
	expectCommitState(t, tx, "23514")
}

// 专用测试库内验证已禁止登录的退役写者仍可能留有旧会话。
package migrations

import (
	"crypto/rand"
	"database/sql"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"net/url"
	"testing"
)

// TestPER0003SurvivingConnection 只冻结登录资格不足以证明旧连接已经退出。
func TestPER0003SurvivingConnection(t *testing.T) {
	db := isolatedDB(t)
	old, role := perOldWriter(t, db)
	var installer string
	checkOK(t, db.QueryRowContext(t.Context(), "select session_user").Scan(&installer))
	f := PERFence{Installer: installer, Version: "0010", Retired: []string{role}, Frozen: true}
	if VerifyPERFence(t.Context(), db, f) == nil {
		t.Fatal("退役账号仍有活动连接")
	}
	checkOK(t, old.Close())
	// 等待服务端确认关闭，禁止用固定休眠掩盖连接残留。
	waitPERDrain(t, db, role)
	checkOK(t, VerifyPERFence(t.Context(), db, f))
}

// perOldWriter 仅在本轮两个隔离目标建立临时登录者，禁用后留存其已连接会话。
func perOldWriter(t *testing.T, db *sql.DB) (*sql.DB, string) {
	t.Helper()
	u := isolatedDSN(t)
	if u.Path != "/plat_test" || (u.Port() != "55488" && u.Port() != "55647") {
		t.Fatal("旧连接试验目标不符")
	}
	name, secret := "old_per_"+rand.Text(), rand.Text()
	createPERWriter(t, db, name, secret)
	// 先实际连接，再禁止后续登录，保留原会话。
	u.User = url.UserPassword(name, secret)
	c, err := sql.Open("postgres", u.String())
	checkOK(t, err)
	t.Cleanup(func() { checkOK(t, c.Close()) })
	if c.PingContext(t.Context()) != nil {
		t.Fatal("未建立独立旧连接")
	}
	mustExec(t, db, "ALTER ROLE "+pq.QuoteIdentifier(name)+" NOLOGIN")
	return c, name
}

// createPERWriter 只在事务内通过绑定参数设置一次性合成凭证，禁回显异常和凭据。
func createPERWriter(t *testing.T, db *sql.DB, name, secret string) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	if _, err = tx.ExecContext(t.Context(), "SELECT set_config('lab.actor',$1,true),set_config('lab.once',$2,true)", name, secret); err != nil {
		t.Fatal("未能注入合成凭据")
	}
	// 只在当前事务内读取一次性角色材料。
	const create = `DO $$ BEGIN EXECUTE format('CREATE ROLE %I LOGIN PASSWORD %L',current_setting('lab.actor'),current_setting('lab.once')); END $$`
	if _, err = tx.ExecContext(t.Context(), create); err != nil {
		t.Fatal("未能初始化临时写者")
	}
	checkOK(t, tx.Commit())
	t.Cleanup(func() {
		if _, err := db.Exec("DROP ROLE " + pq.QuoteIdentifier(name)); err != nil {
			t.Error("未释放旧连接夹具")
		}
	})
}

// waitPERDrain 在数据库内部限时确认退出，不更改或终止任何连接。
func waitPERDrain(t *testing.T, db *sql.DB, role string) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	_, err = tx.ExecContext(t.Context(), "SELECT set_config('lab.actor',$1,true)", role)
	checkOK(t, err)
	// 逐次刷新统计视图，超出等待上限即失败。
	_, err = tx.ExecContext(t.Context(), `DO $$ BEGIN
 FOR i IN 1..100 LOOP
 PERFORM pg_stat_clear_snapshot();
 IF NOT EXISTS (SELECT FROM pg_stat_activity WHERE usename=current_setting('lab.actor')) THEN RETURN; END IF;
 PERFORM pg_sleep(0.01);
 END LOOP;
 RAISE EXCEPTION 'session still active';
 END $$`)
	checkOK(t, err)
}

// 退役锁释放后，即使旧进程仍持有旧密钥，也不得再次生成旧版资料。
package data

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0019StaleWrite 模拟已停版的密钥簿在退役之后重新发起写入。
func TestPER0019StaleWrite(t *testing.T) {
	ctx, old, r := editions19(t)
	q := write19(t, ctx, r, []byte("synthetic-higher"))
	if err := r.Retire(ctx, "ID", 1, approved19); err != nil {
		t.Fatal(err)
	}
	rejectOld19(t, ctx, old)
	// 物理清除后也不得丢掉已使用过的版本边界。
	r.DB.HcmPerSecret.UpdateOneID(q.Ref.ID).SetEraseState("PURGED").SetPurgedAt(time.Now().UTC()).ClearCipher().ExecX(ctx)
	rejectOld19(t, ctx, old)
}

// rejectOld19 必须拒绝旧写、记系统故障且不留下旧版资料。
func rejectOld19(t *testing.T, ctx context.Context, old SecretRepo) {
	t.Helper()
	tx, err := old.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(prev)
	// 旧进程的输入本身合法。
	_, err = old.Write(ctx, tx, SecretWrite{Use: use19(), Item: "ID", Kind: "PASSPORT", Plain: []byte("synthetic-late")})
	if err == nil {
		t.Fatal("退钥后旧进程仍接受写入", tx.Commit())
	}
	if tx.Rollback() != nil || !strings.Contains(out.String(), "FAILED") || strings.Contains(out.String(), "synthetic") {
		t.Fatal("过期进程没有安全地记录系统故障")
	}
}

// TestPER0019StaleEmpty 不得借用其他用途或企业的记录为无后继资料的版本退役。
func TestPER0019StaleEmpty(t *testing.T) {
	ctx, _, r := editions19(t)
	if r.Retire(ctx, "ID", 1, approved19) == nil {
		t.Fatal("没有新版依据仍退钥")
	}
	// 其他企业和本企业其他用途均不是 ID 的后继版本。
	for _, k := range []KeyEdition{{2, "ID", 2}, {1, "CARD", 2}} {
		r.DB.HcmPerSecret.Create().SetTenantID(k.Tenant).SetUID("synthetic").SetItem(k.Item).SetCommandID(3).
			SetCipher([]byte("synthetic")).SetDigest(strings.Repeat("a", 64)).SetKeyVersion(k.Version).ExecX(ctx)
	}
	if r.Retire(ctx, "ID", 1, approved19) == nil {
		t.Fatal("其他企业或用途越界")
	}
}

// TestPER0019StaleReseal 旧进程也不能通过重封写回已退役的中间版本。
func TestPER0019StaleReseal(t *testing.T) {
	db, ctx := db19(t)
	keys := keys19("ID")
	q := write19(t, ctx, repo19(t, db, keys), []byte("synthetic-original"))
	keys = append(keys, key19(keys[0].Keys.MatchKey, "ID", 2))
	old := repo19(t, db, keys)
	current := repo19(t, db, append(keys, key19(keys[0].Keys.MatchKey, "ID", 3)))
	write19(t, ctx, current, []byte("synthetic-new"))
	if current.Retire(ctx, "ID", 2, approved19) != nil {
		t.Fatal("未能退掉中间版")
	}
	// 同一原件只能升级至仍可用的新版。
	if _, err := old.Reseal(ctx, q.Ref, 1); err == nil || db.HcmPerSecret.GetX(ctx, q.Ref.ID).KeyVersion != 1 {
		t.Fatal("旧进程仍能重封至已退版")
	}
	rotate19(t, ctx, current, q.Ref)
}

// TestPER0019StaleSnapshot 老快照不能看到刚提交的新版，故不得用于写入。
func TestPER0019StaleSnapshot(t *testing.T) {
	ctx, old, r := editions19(t)
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	if tx.HcmPerSecret.Query().CountX(ctx) != 0 {
		t.Fatal("初始快照非空")
	}
	// 独立连接提交新版，原事务的可见性保持不变。
	write19(t, ctx, r, []byte("synthetic-active"))
	if r.Retire(ctx, "ID", 1, approved19) != nil {
		t.Fatal("没有退役")
	}
	staleSnapshot19(t, ctx, tx, old)
}

// staleSnapshot19 验证调用方预先取得的快照不得绕过当前版本核对。
func staleSnapshot19(t *testing.T, ctx context.Context, tx *ent.Tx, r SecretRepo) {
	_, err := r.Write(ctx, tx, SecretWrite{Use: use19(), Item: "ID", Kind: "PASSPORT", Plain: []byte("synthetic-obsolete")})
	if tx.Rollback() != nil || err == nil {
		t.Fatal("历史快照未阻断旧写")
	}
}

// TestPER0019StalePart 后继版本的临时文件已清除时，同企业旧进程仍然不能登记分块。
func TestPER0019StalePart(t *testing.T) {
	u, ctx, now := fixture20(t)
	keys := keys19("TEMP")
	old := u
	old.Store = repo19(t, u.Store.DB, keys)
	u.Store = repo19(t, u.Store.DB, append(keys, key19(keys[0].Keys.MatchKey, "TEMP", 2)))
	raw := []byte("synthetic-fragment")
	p := send20(t, ctx, u, raw)
	*now = now.Add(25 * time.Hour)
	if _, err := u.Sweep(ctx, 1, 0); err != nil || u.Store.Retire(ctx, "TEMP", 1, approved19) != nil {
		t.Fatal("新块清理后退钥失败")
	}
	// 模拟重启后重开合法的首传。
	p.Command++
	begin20(t, ctx, old, p)
	if _, err := old.Receive(ctx, part20(p, 1, raw)); err == nil || u.Store.DB.HcmPerPart.Query().CountX(ctx) != 1 {
		t.Fatal("旧进程重新登记分块")
	}
}

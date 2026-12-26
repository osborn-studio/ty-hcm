// 轮换评审反例，快照只保留稳定定位，退役必须能区分未清责任。
package data

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// editions19 旧版创建业务对象，当前版本双读新写。
func editions19(t *testing.T) (context.Context, SecretRepo, SecretRepo) {
	db, ctx := db19(t)
	keys := keys19("ID")
	return ctx, repo19(t, db, keys), repo19(t, db, append(keys, key19(keys[0].Keys.MatchKey, "ID", 2)))
}

// approved19 模拟外部已停止旧写、完成排空和备份核对。
func approved19(context.Context, KeyEdition) error { return nil }

// TestPER0019RetireCheck 退役后重复操作不能再次请求库外核对。
func TestPER0019RetireCheck(t *testing.T) {
	ctx, _, r := editions19(t)
	write19(t, ctx, r, []byte("synthetic-successor"))
	if err := r.Retire(ctx, "ID", 1, approved19); err != nil {
		t.Fatal(err)
	}
	calls := 0
	check := func(context.Context, KeyEdition) error { calls++; return nil }
	// 缺版、已经卸载和仍在写入均不得触发回调。
	for _, v := range []int32{0, -1, 1, 2, 3} {
		if r.Retire(ctx, "ID", v, check) == nil {
			t.Fatal("未装载或活动版本被退役")
		}
	}
	if calls != 0 {
		t.Fatal("错误版本仍触发库外操作")
	}
}

// TestPER0019ConcurrentRetire 同一版本只可有一个进入库外核对和卸载。
func TestPER0019ConcurrentRetire(t *testing.T) {
	ctx, _, r := editions19(t)
	write19(t, ctx, r, []byte("synthetic-successor"))
	started, release := make(chan struct{}), make(chan struct{})
	out := make(chan bool, 2)
	check := func(context.Context, KeyEdition) error { close(started); <-release; return nil }
	go func() { out <- r.Retire(ctx, "ID", 1, check) == nil }()
	<-started
	// 另一个请求不得在前一请求核对时卸载同一版本。
	go func() { out <- r.Retire(ctx, "ID", 1, approved19) == nil }()
	checkSingle19(t, release, out)
}

// checkSingle19 只有一笔能通过核对并卸载。
func checkSingle19(t *testing.T, release chan struct{}, out chan bool) {
	select {
	case <-out:
		close(release)
		<-out
		t.Fatal("并发退役越过核对")
	case <-time.After(40 * time.Millisecond):
		close(release)
	}
	first, second := <-out, <-out
	if first == second {
		t.Fatal("同一版本退役次数不等于一次")
	}
}

// TestPER0019Resolve 不修改冻结快照即可重取已重封原件，原 CAS 版本仍不能重放。
func TestPER0019Resolve(t *testing.T) {
	ctx, before, now := editions19(t)
	raw := []byte("synthetic-only")
	q := write19(t, ctx, before, raw)
	frozen, err := json.Marshal(q.Ref.Freeze())
	if err != nil || bytes.Contains(frozen, raw) || bytes.Contains(frozen, []byte("version")) {
		t.Fatal("快照固化了可变版本或原文")
	}
	next := rotate19(t, ctx, now, q.Ref)
	denied19(t, ctx, now, q)
	// 库内不可变定位和快照不变，业务锁内另解析最新行版本。
	q.Ref = resolve19(t, now, ctx, frozen)
	got, err := now.Read(ctx, q)
	if err != nil || !bytes.Equal(got, raw) || q.Ref != next {
		t.Fatal("轮换后快照无法验读")
	}
}

// resolve19 换一个不变编号不能读出其他密文；解析过程不产生任何查看许可。
func resolve19(t *testing.T, r SecretRepo, ctx context.Context, raw []byte) SecretRef {
	var link SecretLink
	if json.Unmarshal(raw, &link) != nil {
		t.Fatal("冻结定位不可读取")
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := link.Resolve(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	// 只解析定位不代表已获查看权限。
	deniedLink19(t, ctx, tx, link)
	if r.DB.HcmPerViewLog.Query().CountX(ctx) != 0 {
		t.Fatal("仅取版本不应形成授准")
	}
	return ref
}

// deniedLink19 篡改 UID 后拒绝解析。
func deniedLink19(t *testing.T, ctx context.Context, tx *ent.Tx, link SecretLink) {
	link.UID += "x"
	if _, err := link.Resolve(ctx, tx); err == nil || tx.Rollback() != nil {
		t.Fatal("跨 UID 解析或事务异常")
	}
}

// TestPER0019Blockers 所有未清除载体均阻止退钥，返回固定类别计数。
func TestPER0019Blockers(t *testing.T) {
	ctx, old, r := editions19(t)
	for _, state := range []string{"OPEN", "SEALED", "DELETING", "OBJECT"} {
		q := write19(t, ctx, old, []byte("synthetic-material"))
		setStorage19(ctx, r.DB, q.Ref.ID, state)
	}
	// 只输出安全汇总，不能夹带对象键、UID、明文或事项。
	err := r.Retire(ctx, "ID", 1, approved19)
	var b *RetirementBlocked
	if !errors.As(err, &b) || b.Inline != 1 || b.Objects != 1 || b.Sealed != 1 || b.Deleting != 1 || strings.Contains(err.Error(), "synthetic") {
		t.Fatal("未区分轮换阻塞类别")
	}
}

// setStorage19 仅用合成对象键模拟外置旧件。
func setStorage19(ctx context.Context, db *ent.Client, id int64, state string) {
	b := db.HcmPerSecret.UpdateOneID(id)
	if state == "OBJECT" {
		b.ClearCipher().SetObjectKey("synthetic-object")
	} else {
		b.SetEraseState(state)
	}
	b.ExecX(ctx)
}

// TestPER0019Drain 两份不同密钥簿共享数据库，已写未提交的旧版必须阻止退钥。
func TestPER0019Drain(t *testing.T) {
	ctx, old, r := editions19(t)
	tx, err := old.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Write(ctx, tx, SecretWrite{Use: use19(), Item: "ID", Kind: "PASSPORT", Plain: []byte("synthetic-inflight")})
	if err != nil {
		t.Fatal(err)
	}
	waitWriter19(t, ctx, tx, r)
}

// waitWriter19 另一份密钥簿必须等旧事务结束，再对账并卸载。
func waitWriter19(t *testing.T, ctx context.Context, tx *ent.Tx, r SecretRepo) {
	limited, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	got := r.Retire(limited, "ID", 1, approved19)
	if tx.Commit() != nil || got == nil || limited.Err() == nil {
		t.Fatal("未等待旧写提交")
	}
	var blocked *RetirementBlocked
	if !errors.As(r.Retire(ctx, "ID", 1, approved19), &blocked) || blocked.Inline != 1 {
		t.Fatal("遗漏已提交旧写")
	}
}

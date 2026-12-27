// 分块版本仅在密文载体上，不以 secret 表无记录作为退钥依据。
package data

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestPER0019PartBlocked 临时密钥仍有孤件或分块时不得卸载。
func TestPER0019PartBlocked(t *testing.T) {
	u, ctx, now := fixture20(t)
	keys := keys19("TEMP")
	u.Store = repo19(t, u.Store.DB, keys)
	send20(t, ctx, u, []byte("synthetic-part"))
	next := repo19(t, u.Store.DB, append(keys, key19(keys[0].Keys.MatchKey, "TEMP", 2)))
	var blocked *RetirementBlocked
	err := next.Retire(ctx, "TEMP", 1, approved19)
	if !errors.As(err, &blocked) || blocked.Parts != 1 {
		t.Fatal("旧分块仍在却退钥")
	}
	// 旧件清理后仍需有同用途后继版的登记。
	*now = now.Add(25 * time.Hour)
	confirmNextPart19(t, ctx, u, next)
	if err = next.Retire(ctx, "TEMP", 1, approved19); err != nil {
		t.Fatal(err)
	}
}

// TestPER0019PartDrain 已取得退役独占锁时不能插入未核过的新分块占位。
func TestPER0019PartDrain(t *testing.T) {
	u, ctx, _ := fixture20(t)
	p := plan20([]byte("x"))
	begin20(t, ctx, u, p)
	tx, err := u.Store.DB.Tx(ctx)
	if err != nil || keyFence(ctx, tx, p.Tenant, true) != nil {
		t.Fatal("退役锁未取得")
	}
	limited, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	// 退钥前须阻塞登记，超时不产生待存记录。
	_, err = u.reserve(limited, part20(p, 1, []byte("x")))
	if tx.Rollback() != nil || err == nil || limited.Err() == nil || u.Store.DB.HcmPerPart.Query().CountX(ctx) != 0 {
		t.Fatal("退役中写入新分块")
	}
}

// confirmNextPart19 实际登记新版分块，为退钥提供持久的版本下界。
func confirmNextPart19(t *testing.T, ctx context.Context, u UploadRepo, next SecretRepo) {
	if _, err := u.Sweep(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	var blocked *RetirementBlocked
	if !errors.As(next.Retire(ctx, "TEMP", 1, approved19), &blocked) || blocked.NoSuccessor != 1 || blocked.Parts != 0 {
		t.Fatal("临时块没有新版依据仍退钥")
	}
	// 核对新版登记后再重试卸载。
	u.Store = next
	raw := []byte("synthetic-successor")
	p := plan20(raw)
	p.Command++
	begin20(t, ctx, u, p)
	if _, err := u.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
}

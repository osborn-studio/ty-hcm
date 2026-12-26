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
	// 清理未归属的过期旧件后即可重新核查。
	*now = now.Add(25 * time.Hour)
	if _, err = u.Sweep(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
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

// 竞争写和异常目录都可能使先前的清单过时，物理删除必须以最新状态为准。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0056Unexpired 清单中尚无一人到期时，不能只因是混件就撤销所有权利。
func TestPER0056Unexpired(t *testing.T) {
	f := fixture56(t)
	f.scope.Mixed = true
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	k, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || k.Epoch != 0 {
		t.Fatal("未到期进入删除")
	}
	if body, err := f.repo.Store.Read(f.ctx, f.q); err != nil || len(body) == 0 {
		t.Fatal("未到期混件被提前撤权")
	}
}

// TestPER0056Alias 不可复用键被第二份资料占用时停删，不能只核本行用途。
func TestPER0056Alias(t *testing.T) {
	f := fixture56(t)
	k := f.external(t)
	key := *f.row().ObjectKey
	other := write19(t, f.ctx, f.repo.Store, []byte("synthetic-other"))
	db := f.repo.Store.DB
	db.HcmPerSecret.UpdateOneID(other.Ref.ID).ClearCipher().SetObjectKey(key).ExecX(f.ctx)
	if _, err := f.repo.Prepare(f.ctx, k); err == nil || f.row().EraseState != "SEALED" {
		t.Fatal("重复版本键被授权删除")
	}
}

// TestPER0056Concurrent 两个领取者的独立事务最多生成一次新的发送授权。
func TestPER0056Concurrent(t *testing.T) {
	f := fixture56(t)
	k := f.external(t)
	result := make(chan per.PurgeAction, 2)
	for range 2 {
		go func() {
			o, err := f.repo.Prepare(f.ctx, k)
			if err != nil {
				result <- 0
				return
			}
			result <- o.Action
		}()
	}
	// 无论事务次序，都只能有一发一查。
	first, second := <-result, <-result
	if first == second || first+second != per.PurgeSend+per.PurgeCheck || first == 0 || second == 0 {
		t.Fatal("多个事务重复取得删除授权")
	}
}

// TestPER0056Identity 跨企业、过期代次或同一对象的错误定位不能用于登记删除。
func TestPER0056Identity(t *testing.T) {
	f := fixture56(t)
	k := f.seal(t)
	bad := []per.PurgeKey{k, k, k, k, k, k}
	bad[0].Tenant++
	bad[1].ID++
	bad[2].UID += "x"
	bad[3].Item = "CARD"
	bad[4].Epoch++
	bad[5].Epoch = 0
	for _, key := range bad {
		f.paused(t, key)
	}
}

// TestPER0056NewUse 封闭后并发添加新用途时，必须停删且不允许恢复旧读。
func TestPER0056NewUse(t *testing.T) {
	f := fixture56(t)
	k := f.seal(t)
	other := f.second(t)
	f.paused(t, k)
	other.Ref = reference(f.row())
	denied19(t, f.ctx, f.repo.Store, other)
	// 即使错误的日期结论也不能跳过新用途的封闭。
	f.keep = 0
	f.paused(t, k)
}

// TestPER0056Pending 未核明先关闭本份读取，继续保留原文，后续恢复不重开旧件。
func TestPER0056Pending(t *testing.T) {
	f := fixture56(t)
	id := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	f.pending = id
	k, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || k.Epoch != 0 || !f.hasCipher() {
		t.Fatal("待核先删")
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
	// 核实暂留时保留密文，原授权仍不能恢复。
	f.pending = 0
	f.keep = id
	k, err = f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || k.Epoch != 0 || !f.hasCipher() {
		t.Fatal("其他合法用途被删")
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
}

// TestPER0056UnmappedSeal 新件即使被异常标记为零代封闭，也不得走迁出补办路径。
func TestPER0056UnmappedSeal(t *testing.T) {
	f := fixture56(t)
	f.row().Update().SetEraseState("SEALED").ExecX(f.ctx)
	f.notSealed(t)
	if !f.hasCipher() || f.row().EraseState != "SEALED" {
		t.Fatal("无迁出凭据的新件被重开或清除")
	}
}

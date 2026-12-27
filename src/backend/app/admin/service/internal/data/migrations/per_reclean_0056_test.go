// 恢复只动隔离目录中的合成副本，旧迁出入口不能替代保护期复清。
package migrations

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPER0056PhysicalArchive 旧备份使原件再现，重启必须先拦截，复清后须重新盘点。
func TestPER0056PhysicalArchive(t *testing.T) {
	raw := []byte("synthetic-reappeared")
	a := moved56(t, raw)
	p := a.restart(t)
	checkOK(t, os.WriteFile(filepath.Join(a.file.root, a.file.key), raw, 0600))
	if PreparePER(t.Context(), a.db, p, legacyCreate56) == nil {
		t.Fatal("恢复出原件仍通过盘点")
	}
	// 旧许可和已切换目录不能混用。
	c, key := a.conversion(t)
	c.Fence.Version = "0011"
	if c.Transfer(t.Context(), a.db, signConversion8(t, c, key)) == nil {
		t.Fatal("旧迁出入口跨期清旧")
	}
	a.wrongLocation(t)
	a.verifyReclean(t, raw)
	requireMoved8(t, a.db, a.piece, a.file)
	checkOK(t, PreparePER(t.Context(), a.db, a.restart(t), legacyCreate56))
}

// restart 使用同一合成停写身份并重新采集实际保护目录与企业账面。
func (a *archiveTrial56) restart(t *testing.T) PERPermit {
	t.Helper()
	c, _ := a.conversion(t)
	c.Fence.Version = "0011"
	inv := captureTrial8(t, a.db)
	return PERPermit{Database: c.Database, Schema: c.Schema, Fence: c.Fence, Before: inv, Restored: inv, Expires: time.Now().Add(10 * time.Minute).Unix(), Created: inv.Fingerprint, Installed: PERGuardFingerprint()}
}

// legacyCreate56 保护库不允许再走旧建表入口。
func legacyCreate56() error { return errPERGate }

// proof 取隔离区外核定的原位置和清除水位，不从恢复库自行生成可信凭据。
func (a *archiveTrial56) proof(t *testing.T) (PERReclean, PERApproval) {
	t.Helper()
	c, key := a.conversion(t)
	c.Fence.Version = "0011"
	p := PERReclean{Conversion: c, Isolated: true, Through: 41, UID: a.ref.UID, Secret: a.ref.ID,
		Version: a.ref.Version, State: "MOVED", Receipt: a.piece.Proof, Location: archiveDigest([]byte(a.file.key))}
	if a.events.Seal.Version > 0 {
		p.Version = a.events.Seal.Version
		p.Epoch = a.events.Seal.Key.Epoch
	}
	// 已销毁件没有密文设施，原回执绑定确切代次与版本。
	vault := a.vault
	if a.events.Receipt.Version > 0 {
		p.State, p.Version, p.Receipt = "CLEARED", a.events.Receipt.Version, "synthetic-purged"
		vault = nil
	}
	body, err := json.Marshal(p)
	checkOK(t, err)
	return p, PERApproval{Public: key.Public().(ed25519.PublicKey), Signature: ed25519.Sign(key, body), Vault: vault}
}

// current56 独立核对的最新水位只对原企业和本次隔离任务有效。
func current56(_ context.Context, p PERReclean) (int64, error) {
	if p.Conversion.Piece.Tenant != 1 || p.State == "CLEARED" && p.Receipt != "synthetic-purged" {
		return 0, errPERGate
	}
	return 41, nil
}

// verifyReclean 错件、错误水位、错签名不能触碰原文件，重复复清仍须核对。
func (a *archiveTrial56) verifyReclean(t *testing.T, raw []byte) {
	t.Helper()
	ctx := t.Context()
	p, approval := a.proof(t)
	wrong := p
	wrong.Conversion.Piece.Row++
	late := func(context.Context, PERReclean) (int64, error) { return 42, nil }
	if wrong.Reclean(ctx, a.db, approval, current56) == nil || p.Reclean(ctx, a.db, approval, late) == nil || a.file.absent() {
		t.Fatal("错签名或落后清单仍复清")
	}
	// 内容与登记不符时即便许可正确也不能删除。
	path := filepath.Join(a.file.root, a.file.key)
	checkOK(t, os.WriteFile(path, []byte("different"), 0600))
	if p.Reclean(ctx, a.db, approval, current56) == nil || a.file.absent() {
		t.Fatal("错件被删")
	}
	checkOK(t, os.WriteFile(path, raw, 0600))
	checkOK(t, p.Reclean(ctx, a.db, approval, current56))
	checkOK(t, p.Reclean(ctx, a.db, approval, current56))
	if !a.file.absent() {
		t.Fatal("旧物理副本未复清")
	}
}

// TestPER0056ClearedArchive 恢复时只剩已清回执，禁止重建原密文和放行待清的第二份副本。
func TestPER0056ClearedArchive(t *testing.T) {
	raw := []byte("synthetic-cleared-archive")
	a := moved56(t, raw)
	a.expire(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	k, err := a.repo.Seal(ctx, a.ref)
	checkOK(t, err)
	a.finish(t, k)
	a.vault = nil
	path := filepath.Join(a.file.root, a.file.key)
	checkOK(t, os.WriteFile(path, raw, 0600))
	a.verifyReclean(t, raw)
	a.finish(t, k)
	// 复清结束仍可能再度恢复，绝不能凭上次任务成功直接开放。
	p := a.restart(t)
	checkOK(t, os.WriteFile(path, raw, 0600))
	if PreparePER(ctx, a.db, p, legacyCreate56) == nil {
		t.Fatal("漏掉再次恢复的旧件")
	}
	a.verifyReclean(t, raw)
	checkOK(t, PreparePER(ctx, a.db, a.restart(t), legacyCreate56))
}

// wrongLocation 同一旧文件号重绑为另一位置，即使复制相同字节也不得沿用旧授权。
func (a *archiveTrial56) wrongLocation(t *testing.T) {
	t.Helper()
	p, approval := a.proof(t)
	other := archiveFile8{root: a.file.root, key: rand.Text()}
	checkOK(t, os.WriteFile(filepath.Join(other.root, other.key), []byte("synthetic-reappeared"), 0600))
	const q = "UPDATE files SET file_guid=$1 WHERE tenant_id=$2 AND id=$3"
	checkOK(t, execPER0004(t, a.db, q, other.key, a.piece.Tenant, a.piece.File))
	if p.Reclean(t.Context(), a.db, approval, current56) == nil || other.absent() || a.file.absent() {
		t.Fatal("误删重绑后的文件")
	}
	// 还原登记后，未在清单内的新件仍由测试临时目录独立回收。
	checkOK(t, execPER0004(t, a.db, q, a.file.key, a.piece.Tenant, a.piece.File))
}

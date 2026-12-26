// 许可限库限模式，旧程序与存在对账差异的库均不得借此授权写入。
package migrations

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

// signGuard9 使用短期独立签发密钥，覆盖许可和两次演练摘要。
func signGuard9(t *testing.T, db *sql.DB) PERPermit {
	t.Helper()
	c, key := conversion8(t, db, PERPiece{})
	before := captureTrial8(t, db)
	p := PERPermit{Database: c.Database, Schema: c.Schema, Fence: c.Fence, Before: before, Restored: before,
		Expires: time.Now().Add(time.Minute).Unix(), Created: before.Fingerprint, Installed: per0011TrustedFingerprint}
	p.Fence.Version = "0011"
	body, err := json.Marshal(p)
	checkOK(t, err)
	// 安装侧仅接收公钥和签名，不持有私钥。
	enc := base64.StdEncoding.EncodeToString
	verified, err := ReadPERPermit(enc(body)+"."+enc(ed25519.Sign(key, body)), enc(key.Public().(ed25519.PublicKey)))
	checkOK(t, err)
	return verified
}

// TestPER0009Approved 仅命中同版签发目标时可升级。重启拒绝跌回兼容建表流程。
func TestPER0009Approved(t *testing.T) {
	db := per0004OrgTaskDB(t)
	p := signGuard9(t, db)
	create := func() error { t.Fatal("保护阶段不得调用旧建表入口"); return nil }
	checkOK(t, PreparePER(t.Context(), db, p, create))
	first := seatIndex6(t, db)
	requireSeatKey9(t, db, "tenant_id,revision_id,segment_no,slice_no")
	// 原签名在新目录失效，必须重新核准实际结构。
	if PreparePER(t.Context(), db, p, create) == nil {
		t.Fatal("允许复用升级前凭据")
	}
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), create))
	if first != seatIndex6(t, db) {
		t.Fatal("恢复原席位键")
	}
}

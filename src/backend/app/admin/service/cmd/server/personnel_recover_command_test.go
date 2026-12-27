// 恢复复清命令只接受部署公钥验签清单、独立最新进度和隔离停写证明。
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per"
)

// recleanTestKey 生成仅用于本测试的签发密钥。
func recleanTestKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

// writeRecleanFile 按部署文件结构写入签名清单，未知字段测试另行追加。
func writeRecleanFile(t *testing.T, path string, proof recleanProof, priv ed25519.PrivateKey) {
	t.Helper()
	raw, err := json.Marshal(proof)
	if err != nil {
		t.Fatal(err)
	}
	file := recleanFile{Proof: proof, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))}
	body, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
}

// recleanProofSample 返回一份仅用于签章和字段校验的合成清单。
func recleanProofSample() recleanProof {
	return recleanProof{Tenant: 1, ID: 2, UID: "synthetic-uid", Item: "ASSET", Epoch: 1, Through: 9,
		SealVersion: 2, SealRevoked: []recleanUse{{Tenant: 1, ID: 4, Version: 1}}, ReceiptVersion: 3}
}

// TestPersonnelRecleanOptions 只新增一个受控本机命令，不接受多余参数。
func TestPersonnelRecleanOptions(t *testing.T) {
	init, err := options([]string{"recover-personnel-purge"})
	if err != nil || init {
		t.Fatal("未识别恢复复清命令", init, err)
	}
	if _, err = options([]string{"recover-personnel-purge", "extra"}); err == nil {
		t.Fatal("恢复复清接受了额外参数")
	}
}

// TestPersonnelRecleanInput 清单必须由部署公钥验签，未知字段、清单自报公钥和篡改均拒绝。
func TestPersonnelRecleanInput(t *testing.T) {
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	proof := recleanProofSample()
	writeRecleanFile(t, path, proof, priv)
	got, err := readPersonnelRecleanProof(path, pub)
	if err != nil || got.Through != 9 || got.Seal.Key.UID != "synthetic-uid" || got.Seal.Version != 2 || got.Receipt.Version != 3 || len(got.Seal.Revoked) != 1 {
		t.Fatal("签名恢复清单读取错误", got, err)
	}
	// 未知字段和清单自报公钥都不能借 JSON 兼容绕过。
	var raw map[string]any
	body, _ := os.ReadFile(path)
	if json.Unmarshal(body, &raw) != nil {
		t.Fatal("读取测试清单失败")
	}
	raw["unknown"] = true
	if err = os.WriteFile(path, mustJSON(t, raw), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readPersonnelRecleanProof(path, pub); err == nil {
		t.Fatal("未知清单字段被接受")
	}
	writeRecleanFile(t, path, proof, priv)
	fileRaw := map[string]any{}
	body, _ = os.ReadFile(path)
	if json.Unmarshal(body, &fileRaw) != nil {
		t.Fatal("读取测试清单失败")
	}
	fileRaw["publicKey"] = base64.StdEncoding.EncodeToString(pub)
	if err = os.WriteFile(path, mustJSON(t, fileRaw), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readPersonnelRecleanProof(path, pub); err == nil {
		t.Fatal("清单自报公钥被接受")
	}
	// 换一把部署公钥必须拒绝原签名。
	writeRecleanFile(t, path, proof, priv)
	other, _ := recleanTestKey(t)
	if _, err = readPersonnelRecleanProof(path, other); err == nil {
		t.Fatal("错签发公钥仍被接受")
	}
	if _, err = readPersonnelRecleanProof(path, nil); err == nil {
		t.Fatal("缺少部署公钥仍被接受")
	}
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = readPersonnelRecleanProof(path, pub); err == nil {
		t.Fatal("非私有清单被接受")
	}
}

// mustJSON 只用于测试清单改写。
func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// TestPersonnelRecleanDeployKey 签发公钥只接受部署侧严格 Base64 的 Ed25519 公钥。
func TestPersonnelRecleanDeployKey(t *testing.T) {
	pub, _ := recleanTestKey(t)
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "PLAT_PER_SIGN_KEY" {
				return v
			}
			return ""
		}
	}
	if got, err := recleanSignKey(env(base64.StdEncoding.EncodeToString(pub))); err != nil || string(got) != string(pub) {
		t.Fatal("部署公钥读取失败", err)
	}
	for _, raw := range []string{"", "not-base64", base64.StdEncoding.EncodeToString([]byte("short")), base64.StdEncoding.EncodeToString(make([]byte, 31))} {
		if _, err := recleanSignKey(env(raw)); err == nil {
			t.Fatal("无效部署公钥被接受", raw)
		}
	}
}

// TestPersonnelRecleanIsolationOnly 非隔离库、缺少部署声明或存在其他活动事务时拒绝执行。
func TestPersonnelRecleanIsolationOnly(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "PLAT_PER_RECOVERY_ISOLATED" {
				return v
			}
			return ""
		}
	}
	if err := personnelRecleanGate(env(""), t.Context(), db); err == nil {
		t.Fatal("未声明隔离仍放行")
	}
	if err := personnelRecleanGate(func(string) string { return "" }, t.Context(), db); err == nil {
		t.Fatal("缺少隔离声明仍放行")
	}
	if err := db.CheckRecoveryIsolation(t.Context()); err != nil {
		t.Fatal("空隔离库被误判", err)
	}
}

// TestPersonnelRecleanIsolationActive 存在其他未结束事务时必须拒绝，不能认定写入已停。
func TestPersonnelRecleanIsolationActive(t *testing.T) {
	db := freshDB(t)
	if err := db.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	env := func(string) string { return "1" }
	tx, err := db.Client.Tx(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.Client().HcmBook.Query().Count(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = personnelRecleanGate(env, t.Context(), db); err == nil {
		t.Fatal("存在活动事务仍放行恢复复清")
	}
}

// TestPersonnelRecleanGate 写入关闭、缺少清单或未接入库外副本时命令不接触业务数据。
func TestPersonnelRecleanGate(t *testing.T) {
	db := freshDB(t)
	t.Setenv("PLAT_PER_RECOVERY_FILE", "")
	if err := recoverPersonnelPurge(t.Context(), db); err == nil {
		t.Fatal("写入关闭时仍执行恢复复清")
	}
	enablePersonnelWrites(t)
	if err := recoverPersonnelPurge(t.Context(), db); err == nil {
		t.Fatal("缺少清单仍执行恢复复清")
	}
}

// TestPersonnelRecleanUnconfigured 正式部署未接入库外事件副本时命令拒绝执行。
func TestPersonnelRecleanUnconfigured(t *testing.T) {
	db := freshDB(t)
	enablePersonnelWrites(t)
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	writeRecleanFile(t, path, recleanProofSample(), priv)
	t.Setenv("PLAT_PER_RECOVERY_FILE", path)
	t.Setenv("PLAT_PER_SIGN_KEY", base64.StdEncoding.EncodeToString(pub))
	if err := recoverPersonnelPurge(t.Context(), db); err == nil {
		t.Fatal("未接入库外副本仍执行恢复复清")
	}
}

// TestPersonnelRecleanGateCall 运行命令先核隔离门禁，门禁拒绝时不触碰业务数据。
func TestPersonnelRecleanGateCall(t *testing.T) {
	db := freshDB(t)
	enablePersonnelWrites(t)
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	writeRecleanFile(t, path, recleanProofSample(), priv)
	env := func(k string) string {
		switch k {
		case "PLAT_PER_RECOVERY_FILE":
			return path
		case "PLAT_PER_SIGN_KEY":
			return base64.StdEncoding.EncodeToString(pub)
		case "PLAT_PER_RECOVERY_ISOLATED":
			return "1"
		default:
			return ""
		}
	}
	called := false
	gate := func(context.Context, *localdb.Database) error { called = true; return data.ErrPurgePending }
	runtime := recleanRuntime{Journal: &recleanJournalTest{}, Gate: gate}
	if err := runPersonnelRecover(t.Context(), db, env, runtime); !strings.Contains("资料清除待处理", data.ErrPurgePending.Error()) || !called || err == nil {
		t.Fatal("隔离门禁失败仍继续复清", err, called)
	}
}

// recleanJournalTest 只满足测试接口，门禁拒绝时不应被调用。
type recleanJournalTest struct{ calls int }

// Current 返回固定测试水位。
func (j *recleanJournalTest) Current(context.Context, *ent.Tx, int64) (int64, error) {
	j.calls++
	return 9, nil
}

// Append 记录测试副本写入。
func (j *recleanJournalTest) Append(context.Context, *ent.Tx, data.PurgeEvent) (int64, error) {
	j.calls++
	return 9, nil
}

// Confirm 记录测试回执核对。
func (j *recleanJournalTest) Confirm(context.Context, *ent.Tx, per.PurgeKey, int64) error {
	j.calls++
	return nil
}

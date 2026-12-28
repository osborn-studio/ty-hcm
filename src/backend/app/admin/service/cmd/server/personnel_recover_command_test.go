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
	// 清单只交给本机当前用户读写。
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

// TestPersonnelRecleanInput 清单必须由部署公钥验签并回读同一内容。
func TestPersonnelRecleanInput(t *testing.T) {
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	proof := recleanProofSample()
	writeRecleanFile(t, path, proof, priv)
	got, err := readPersonnelRecleanProof(path, pub)
	if err != nil || got.Through != 9 || got.Seal.Key.UID != "synthetic-uid" || got.Seal.Version != 2 || got.Receipt.Version != 3 || len(got.Seal.Revoked) != 1 {
		t.Fatal("签名恢复清单读取错误", got, err)
	}
}

// TestPersonnelRecleanInputUnknown 拒绝未知字段和清单自报公钥。
func TestPersonnelRecleanInputUnknown(t *testing.T) {
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	proof := recleanProofSample()
	writeRecleanFile(t, path, proof, priv)
	// 未知顶层字段不能被兼容解析忽略。
	raw := readRecleanJSON56(t, path)
	raw["unknown"] = true
	writeRecleanJSON56(t, path, raw)
	if _, err := readPersonnelRecleanProof(path, pub); err == nil {
		t.Fatal("未知清单字段被接受")
	}
	// 公钥只能来自部署侧，清单不能自报。
	writeRecleanFile(t, path, proof, priv)
	raw = readRecleanJSON56(t, path)
	raw["publicKey"] = base64.StdEncoding.EncodeToString(pub)
	writeRecleanJSON56(t, path, raw)
	if _, err := readPersonnelRecleanProof(path, pub); err == nil {
		t.Fatal("清单自报公钥被接受")
	}
}

// TestPersonnelRecleanInputSignature 验证错误公钥、缺失公钥和非私有文件权限均拒绝。
func TestPersonnelRecleanInputSignature(t *testing.T) {
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	writeRecleanFile(t, path, recleanProofSample(), priv)
	// 换一把部署公钥必须拒绝原签名。
	other, _ := recleanTestKey(t)
	if _, err := readPersonnelRecleanProof(path, other); err == nil {
		t.Fatal("错签发公钥仍被接受")
	}
	if _, err := readPersonnelRecleanProof(path, nil); err == nil {
		t.Fatal("缺少部署公钥仍被接受")
	}
	// 权限过宽的文件不得作为私有清单读取。
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPersonnelRecleanProof(path, pub); err == nil {
		t.Fatal("非私有清单被接受")
	}
}

// readRecleanJSON56 只供测试改写顶层 JSON 字段。
func readRecleanJSON56(t *testing.T, path string) map[string]any {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if json.Unmarshal(body, &raw) != nil {
		t.Fatal("读取测试清单失败")
	}
	return raw
}

// writeRecleanJSON56 以私有权限写回测试清单。
func writeRecleanJSON56(t *testing.T, path string, raw map[string]any) {
	t.Helper()
	body, err := json.Marshal(raw)
	if err != nil || os.WriteFile(path, body, 0600) != nil {
		t.Fatal("写回测试清单失败", err)
	}
}

// singleEnv 构造只返回一个固定键值的部署环境。
func singleEnv(key, value string) func(string) string {
	return func(name string) string {
		if name == key {
			return value
		}
		return ""
	}
}

// TestPersonnelRecleanDeployKey 签发公钥只接受部署侧严格 Base64 的 Ed25519 公钥。
func TestPersonnelRecleanDeployKey(t *testing.T) {
	pub, _ := recleanTestKey(t)
	env := singleEnv("PLAT_PER_SIGN_KEY", base64.StdEncoding.EncodeToString(pub))
	if got, err := recleanSignKey(env); err != nil || string(got) != string(pub) {
		t.Fatal("部署公钥读取失败", err)
	}
	// 空值、非 Base64 和长度不符均拒绝。
	for _, raw := range []string{"", "not-base64", base64.StdEncoding.EncodeToString([]byte("short")), base64.StdEncoding.EncodeToString(make([]byte, 31))} {
		if _, err := recleanSignKey(singleEnv("PLAT_PER_SIGN_KEY", raw)); err == nil {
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
	// 没有部署声明或声明为空时不得放行。
	if err := personnelRecleanGate(singleEnv("PLAT_PER_RECOVERY_ISOLATED", ""), t.Context(), db); err == nil {
		t.Fatal("未声明隔离仍放行")
	}
	if err := personnelRecleanGate(func(string) string { return "" }, t.Context(), db); err == nil {
		t.Fatal("缺少隔离声明仍放行")
	}
	// 空隔离库才可通过底层检查。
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
	tx, err := db.Client.Tx(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// 保持一个未结束事务，随后门禁必须拒绝。
	if _, err = tx.Client().HcmBook.Query().Count(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = personnelRecleanGate(func(string) string { return "1" }, t.Context(), db); err == nil {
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
	// 写开关打开但缺少签名清单仍拒绝。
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
	// 签名有效但运行时未接入时仍必须拒绝。
	if err := recoverPersonnelPurge(t.Context(), db); err == nil {
		t.Fatal("未接入库外副本仍执行恢复复清")
	}
}

// recoverTestEnv 提供签名清单、部署公钥和隔离声明。
func recoverTestEnv(path string, public ed25519.PublicKey) func(string) string {
	return func(key string) string {
		switch key {
		case "PLAT_PER_RECOVERY_FILE":
			return path
		case "PLAT_PER_SIGN_KEY":
			return base64.StdEncoding.EncodeToString(public)
		case "PLAT_PER_RECOVERY_ISOLATED":
			return "1"
		default:
			return ""
		}
	}
}

// TestPersonnelRecleanGateCall 运行命令先核隔离门禁，门禁拒绝时不触碰业务数据。
func TestPersonnelRecleanGateCall(t *testing.T) {
	db := freshDB(t)
	enablePersonnelWrites(t)
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	writeRecleanFile(t, path, recleanProofSample(), priv)
	called := false
	gate := func(context.Context, *localdb.Database) error { called = true; return data.ErrPurgePending }
	runtime := recleanRuntime{Journal: &recleanJournalTest{}, Gate: gate}
	// 门禁拒绝时必须在进入复清服务前结束。
	if err := runPersonnelRecover(t.Context(), db, recoverTestEnv(path, pub), runtime); !called || err == nil {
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

// TestPersonnelRecleanRequiresIsolation 部署扩展门禁不能替代命令本身的隔离声明和数据库检查。
func TestPersonnelRecleanRequiresIsolation(t *testing.T) {
	db := freshDB(t)
	enablePersonnelWrites(t)
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "reclean.json")
	writeRecleanFile(t, path, recleanProofSample(), priv)
	called := false
	gate := func(context.Context, *localdb.Database) error { called = true; return nil }
	runtime := recleanRuntime{Journal: &recleanJournalTest{}, Gate: gate}
	// 即使另有运行时门禁，未声明隔离也不得启动复清。
	env := func(key string) string {
		if key == "PLAT_PER_RECOVERY_ISOLATED" {
			return ""
		}
		return recoverTestEnv(path, pub)(key)
	}
	if err := runPersonnelRecover(t.Context(), db, env, runtime); err == nil || called {
		t.Fatal("未声明隔离却进入运行时", err, called)
	}
}

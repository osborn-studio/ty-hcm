// 恢复复清命令只接受显式参数和受限清单文件，真实写入开关默认关闭。
package main

import (
	"os"
	"path/filepath"
	"testing"
)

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

// TestPersonnelRecleanInput 清单保留完整身份和水位，未知字段与公开权限均拒绝。
func TestPersonnelRecleanInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reclean.json")
	body := []byte(`{"tenant":1,"id":2,"uid":"synthetic-uid","item":"ASSET","epoch":1,"isolated":true,"through":9,"latest":9,"prior":[],"sealVersion":2,"sealRevoked":[{"tenant":1,"id":4,"version":1}],"receiptVersion":3}`)
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	proof, err := readPersonnelRecleanProof(path)
	if err != nil || proof.Seal.Key.UID != "synthetic-uid" || proof.Seal.Version != 2 || proof.Receipt.Version != 3 || len(proof.Seal.Revoked) != 1 {
		t.Fatal("恢复清单读取错误", proof, err)
	}
	// 未知字段不能借前向兼容绕过清单核验。
	if err = os.WriteFile(path, append(body[:len(body)-1], []byte(`,"unknown":true}`)...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readPersonnelRecleanProof(path); err == nil {
		t.Fatal("未知清单字段被接受")
	}
	assertRecleanPublicRejected(t, path)
}

// assertRecleanPublicRejected 其他用户可读的清单不能进入恢复命令。
func assertRecleanPublicRejected(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readPersonnelRecleanProof(path); err == nil {
		t.Fatal("非私有清单被接受")
	}
}

// TestPersonnelRecleanGate 未显式打开合成写入或缺少清单时命令不接触业务数据。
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

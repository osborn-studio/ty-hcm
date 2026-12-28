// 分企业只读试算、受控清单迁出、篡改拒绝和中断续做。
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// g1State 保存一份可复用的转换试算和迁出测试现场。
type g1State struct {
	t             *testing.T              // 当前用例。
	f             *maintFixture           // 隔离夹具。
	fence         fenceInput              // 冻结围栏。
	root          string                  // 私有材料根。
	keyPath       string                  // 单版密钥文件。
	signKey       string                  // 当前测试签发方的 Base64 公钥。
	private       ed25519.PrivateKey      // 仅在测试侧持有的签发私钥。
	transferInput conversionTransferInput // 续跑用例共用的同一清单。
}

// newG1State 建立带签章的转换试算和迁出现场。
func newG1State(t *testing.T) g1State {
	t.Helper()
	f := newMaintFixture(t)
	keyPath := writeMaintVault(t, maintVaultRows([2]any{"ID", int32(1)}))
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", root)
	return g1State{t: t, f: f, fence: f.fence(t), root: root, keyPath: keyPath, signKey: signPub(private), private: private}
}

// addPiece 建立一份合成旧附件并返回清单和签名项。
func (s g1State) addPiece(seed fileSeed, raw []byte) (migrations.PERPiece, string, signedConversionInput) {
	seed.root, seed.raw = s.root, raw
	piece, key := s.f.seedFilePiece(s.t, seed)
	item := signConversion(s.t, s.f.conversionInputOf(s.t, piece, s.fence), s.private)
	return piece, key, item
}

// transfer 构造本轮受控迁出输入。
func (s g1State) transfer(items ...signedConversionInput) conversionTransferInput {
	return conversionTransferInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: "transfer-1", Items: items}
}

// call 在限定环境中运行一条维护命令。
func (s g1State) call(fn func(context.Context, *localdb.Database, maintIO) error, input any, env map[string]string) (string, error) {
	return runMaintCommand(s.t, s.f.db, maintCall{fn: fn, input: input, password: s.f.preparerPwd, env: env})
}

// TestMaintConversionTrialReadOnly 试算和默认迁出计划都不得写入或删除旧件。
func TestMaintConversionTrialReadOnly(t *testing.T) {
	s := newG1State(t)
	piece, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-old-a"))
	// 只读试算输出既有 PERTrial 回执。
	trialOut, err := s.call(runConversionTrial, conversionTrialInput{Username: s.f.preparer.Username, BookID: s.f.bookID,
		RequestKey: "trial-1", TenantID: s.f.tenantID, Fence: s.fence}, nil)
	var trial migrations.PERTrial
	if err != nil || json.Unmarshal([]byte(trialOut), &trial) != nil || trial.Tenant != s.f.tenantID || trial.Gaps["FILE"] == 0 {
		t.Fatalf("只读试算失败：%v %s", err, trialOut)
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || countTable(t, s.f, "hcm_per_secret") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("只读试算发生写入或删除旧件")
	}
	// 默认迁出只回报计划，不落映射、不清理原件。
	out, err := s.call(runConversionTransfer, s.transfer(item), map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": s.signKey})
	if err != nil || !json.Valid([]byte(out)) || !strings.Contains(out, `"executed":false`) {
		t.Fatalf("默认计划输出异常：%v %s", err, out)
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("未显式执行仍发生迁出")
	}
	_ = piece
}

// TestMaintConversionTransferTamper 清单被改后签名不匹配，拒绝且不产生写入。
func TestMaintConversionTransferTamper(t *testing.T) {
	s := newG1State(t)
	_, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-old-a"))
	tampered := item
	tampered.Conversion.Piece.Subject = "P2"
	env := map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": s.signKey, "PLAT_PER_MAINT_EXECUTE": "1"}
	if _, err := s.call(runConversionTransfer, s.transfer(tampered), env); err == nil {
		t.Fatal("篡改清单仍被接受")
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("篡改清单触发了写入")
	}
}

// g1ResumeState 保存两份旧附件和同一份签名清单。
type g1ResumeState struct {
	base g1State
	env  map[string]string
	keyA string // 第一件旧件键。
	keyB string // 第二件旧件键。
	rawB []byte // 第二件原字节。
}

// newG1Resume 建立两份旧附件和同一份签名清单。
func newG1Resume(t *testing.T) g1ResumeState {
	t.Helper()
	base := newG1State(t)
	_, keyA, itemA := base.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-old-a"))
	rawB := []byte("synthetic-old-b")
	_, keyB, itemB := base.addPiece(fileSeed{rowID: 85, fileID: 28, revisionID: 102, slot: "PER_b"}, rawB)
	base.transferInput = base.transfer(itemA, itemB)
	env := map[string]string{"PLAT_PER_KEYS_FILE": base.keyPath, "PLAT_PER_SIGN_KEY": base.signKey, "PLAT_PER_MAINT_EXECUTE": "1"}
	return g1ResumeState{base: base, env: env, keyA: keyA, keyB: keyB, rawB: rawB}
}

// interrupt 模拟第二件源缺失，第一件提交后整轮失败等待续做。
func (state g1ResumeState) interrupt(t *testing.T) {
	t.Helper()
	s := state.base
	if err := os.Remove(filepath.Join(s.root, state.keyB)); err != nil {
		t.Fatal(err)
	}
	// 第二件源缺失时第一件已提交，整轮返回失败等待续做。
	if _, err := s.call(runConversionTransfer, s.transferInput, state.env); err == nil || countTable(t, s.f, "hcm_per_archive_map") != 1 {
		t.Fatal("中断未留下已提交第一件")
	}
	if fileExists(filepath.Join(s.root, state.keyA)) {
		t.Fatal("中断后第一件旧原件未清理")
	}
}

// resume 补齐源后重跑同一清单并核对不重复建档。
func (state g1ResumeState) resume(t *testing.T) {
	t.Helper()
	s := state.base
	// 补齐源后同一清单重跑，第一件复用原映射，第二件继续迁出。
	if err := os.WriteFile(filepath.Join(s.root, state.keyB), state.rawB, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.call(runConversionTransfer, s.transferInput, state.env); err != nil {
		t.Fatal("重跑未接着完成", err)
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 2 || countTable(t, s.f, "hcm_per_secret") != 2 {
		t.Fatal("重跑重复建档或未完成")
	}
	if fileExists(filepath.Join(s.root, state.keyA)) || fileExists(filepath.Join(s.root, state.keyB)) {
		t.Fatal("迁出后旧件仍存在")
	}
}

// TestMaintConversionTransferResume 中断后重跑同一清单继续完成且不重复建档。
func TestMaintConversionTransferResume(t *testing.T) {
	state := newG1Resume(t)
	state.interrupt(t)
	state.resume(t)
}

// countTable 通过真实隔离库统计指定维护表行数。
func countTable(t *testing.T, f *maintFixture, table string) int {
	t.Helper()
	var n int
	if err := f.db.MaintenanceSQL().QueryRowContext(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal("统计维护表失败", err)
	}
	return n
}

// fileExists 只检查本轮私有根下的旧件存在性。
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

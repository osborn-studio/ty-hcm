// 维护命令只从部署配置取签发公钥，清单变更和跳过游标都不得掩盖真实状态。
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// signPub 返回测试签发方的 Base64 公钥，仅通过部署环境注入。
func signPub(key ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}

// TestMaintConversionRejectsManifestPublicKey 清单夹带公钥字段必须在线拒绝。
func TestMaintConversionRejectsManifestPublicKey(t *testing.T) {
	s := newG1State(t)
	_, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-old-key"))
	body, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err = json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	// 清单自行携带签发公钥字段时应先被严格 JSON 解码拒绝。
	raw["publicKey"] = signPub(s.private)
	input := map[string]any{"username": s.f.preparer.Username, "bookId": strconv.FormatInt(s.f.bookID, 10),
		"requestKey": "transfer-key", "items": []any{raw}}
	env := map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": signPub(s.private), "PLAT_PER_MAINT_EXECUTE": "1"}
	if _, err = s.call(runConversionTransfer, input, env); err == nil {
		t.Fatal("清单夹带公钥仍被接受")
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("拒绝清单夹带公钥前已发生写入")
	}
}

// rejectedSignerEnvs 给出未部署公钥和部署另一把公钥两种环境。
func rejectedSignerEnvs(t *testing.T, s g1State) []map[string]string {
	t.Helper()
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return []map[string]string{
		{"PLAT_PER_KEYS_FILE": s.keyPath},
		{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": signPub(other)},
	}
}

// TestMaintConversionTrustedSignerKey 签发公钥缺失或不符必须拒绝，部署配置一致才受理。
func TestMaintConversionTrustedSignerKey(t *testing.T) {
	s := newG1State(t)
	_, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-old-sign"))
	// 未部署公钥和部署了另一把公钥都不得放行。
	for _, env := range rejectedSignerEnvs(t, s) {
		if _, err := s.call(runConversionTransfer, s.transfer(item), env); err == nil {
			t.Fatal("签发公钥未部署或错配仍被接受")
		}
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("签发公钥拒绝前已发生写入")
	}
	env := map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": signPub(s.private), "PLAT_PER_MAINT_EXECUTE": "1"}
	if _, err := s.call(runConversionTransfer, s.transfer(item), env); err != nil {
		t.Fatalf("部署公钥一致仍拒绝：%v", err)
	}
}

// dueRejectSetup 建立到期日早于库内业务起算日的清单现场。
func dueRejectSetup(t *testing.T, s g1State) (conversionTransferInput, string, int64) {
	t.Helper()
	seed := fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}
	piece, key, _ := s.addPiece(seed, []byte("synthetic-old-due"))
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	if _, err := s.f.db.MaintenanceSQL().ExecContext(t.Context(), `UPDATE hcm_file_ref SET created_at=$1 WHERE id=$2`, start, piece.Row); err != nil {
		t.Fatal(err)
	}
	// 重签一份到期日早于业务起算日的清单。
	piece.Due = start.Add(-time.Minute)
	signed := signConversion(t, s.f.conversionInputOf(t, piece, s.fence), s.private)
	return s.transfer(signed), key, piece.Row
}

// TestMaintConversionDueRejectedListed 到期日早于库内业务起算日须拒绝并列出该件。
func TestMaintConversionDueRejectedListed(t *testing.T) {
	s := newG1State(t)
	input, key, row := dueRejectSetup(t, s)
	env := map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": signPub(s.private), "PLAT_PER_MAINT_EXECUTE": "1"}
	out, err := s.call(runConversionTransfer, input, env)
	if err == nil {
		t.Fatal("到期日早于业务起算日仍被接受")
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("拒绝到期日前已发生写入")
	}
	var receipt conversionTransferReceipt
	if json.Unmarshal([]byte(out), &receipt) != nil || len(receipt.Rejected) != 1 {
		t.Fatalf("拒绝件未在回执列出：%s", out)
	}
	// 通过回执序号在原清单定位，再核对被拒的原记录及原因。
	rejected := receipt.Rejected[0]
	if rejected.Position != 1 || input.Items[rejected.Position-1].Conversion.Piece.Row != row || rejected.Reason != "SOURCE" {
		t.Fatal("被拒件定位或到期日拒绝分类不符")
	}
}

// TestMaintConversionDueMissingListed 清单未写到期日必须拒绝该件并列出，不用默认值。
func TestMaintConversionDueMissingListed(t *testing.T) {
	s := newG1State(t)
	_, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-old-nodue"))
	signed := item
	signed.Conversion.Piece.Due = ""
	env := map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": signPub(s.private), "PLAT_PER_MAINT_EXECUTE": "1"}
	out, err := s.call(runConversionTransfer, s.transfer(signed), env)
	if err == nil {
		t.Fatal("缺少到期日仍被接受")
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(s.root, key)) {
		t.Fatal("缺少到期日拒绝前已发生写入")
	}
	// 拒绝回执必须列出缺少到期日的清单定位和原因分类。
	var receipt conversionTransferReceipt
	if json.Unmarshal([]byte(out), &receipt) != nil || len(receipt.Rejected) != 1 || receipt.Rejected[0].Reason != "DUE" {
		t.Fatalf("缺少到期日未列出被拒件：%s", out)
	}
}

// TestMaintKeyResealCursorRemaining 游标跳过更早旧版行时不得误报完成并报真实剩余。
func TestMaintKeyResealCursorRemaining(t *testing.T) {
	s := newG2State(t, "ID", 2)
	in := s.resealInput(10)
	in.RequestKey = "reseal-cursor"
	in.AfterID = s.secrets.oldIDs[0]
	out, err := s.call(runKeyReseal, in, s.f.preparerPwd, s.env)
	var got keyResealReceipt
	var raw map[string]any
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || json.Unmarshal([]byte(out), &raw) != nil {
		t.Fatalf("带游标重封回执异常：%v %s", err, out)
	}
	// 只处理较后一行时，更早的旧版行仍存在，不能报完成。
	if got.Resealed != 1 || got.Done || raw["remaining"] != float64(1) || countRowsVersion(t, s.f, 1) != 1 {
		t.Fatalf("游标跳过旧行仍误报完成：%s", out)
	}
	// 从头重扫补做剩余旧版行后才算完成。
	in.AfterID = 0
	in.RequestKey = "reseal-cursor-2"
	out, err = s.call(runKeyReseal, in, s.f.preparerPwd, s.env)
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || !got.Done || got.Remaining != 0 || countRowsVersion(t, s.f, 1) != 0 {
		t.Fatalf("补做剩余旧版行未完成：%v %s", err, out)
	}
}

// TestMaintKeyRetireRejectsRepeat 已退役旧版重复办理必须拒绝且不追加历史。
func TestMaintKeyRetireRejectsRepeat(t *testing.T) {
	s := newG2State(t, "ID", 2)
	s.resealAll(t)
	s.assertCheckerRetires(t)
	if _, err := s.call(runKeyRetire, s.retireInput(s.f.checker, true), s.f.checkerPwd, s.env); err == nil {
		t.Fatal("已退役旧版仍允许重复办理")
	}
	if countEvents(t, s.f, "PER_RETIRE") != 1 {
		t.Fatal("重复退役追加了维护历史")
	}
}

// TestMaintConversionResumeEventOnce 中断重跑同一清单不得重复登记同一件历史。
func TestMaintConversionResumeEventOnce(t *testing.T) {
	state := newG1Resume(t)
	state.interrupt(t)
	if err := os.WriteFile(filepath.Join(state.base.root, state.keyB), state.rawB, 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"PLAT_PER_KEYS_FILE": state.base.keyPath, "PLAT_PER_SIGN_KEY": signPub(state.base.private), "PLAT_PER_MAINT_EXECUTE": "1"}
	if _, err := state.base.call(runConversionTransfer, state.base.transferInput, env); err != nil {
		t.Fatal("重跑未接着完成", err)
	}
	if countTable(t, state.base.f, "hcm_per_archive_map") != 2 || countEvents(t, state.base.f, "PER_CONVERSION_TRANSFER") != 2 {
		t.Fatal("重跑重复登记历史或未完成")
	}
}

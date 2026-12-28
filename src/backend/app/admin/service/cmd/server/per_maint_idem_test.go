// 维护请求幂等、换参拒绝、中断累计和转换清单分键记录。
package main

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// g1ExecEnv 构造显式执行的转换迁出环境。
func g1ExecEnv(s g1State) map[string]string {
	return map[string]string{"PLAT_PER_KEYS_FILE": s.keyPath, "PLAT_PER_SIGN_KEY": s.signKey,
		"PLAT_PER_MATERIAL_DIR": s.root, "PLAT_PER_MAINT_EXECUTE": "1"}
}

// TestMaintConversionReplayOriginal 同号同内容重放只回原结果且不碰旧源。
func TestMaintConversionReplayOriginal(t *testing.T) {
	s := newG1State(t)
	piece, key, item := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-replay-a"))
	input := s.transfer(item)
	env := g1ExecEnv(s)
	first, err := s.call(runConversionTransfer, input, env)
	if err != nil || countTable(t, s.f, "hcm_per_archive_map") != 1 || fileExists(s.root+"/"+key) {
		t.Fatalf("首次迁出失败：%v %s", err, first)
	}
	// 删除源文件登记：若重放仍进入迁出流程会失败，只能返回原受理结果。
	failSourceFile(t, s.f, piece.File)
	second, err := s.call(runConversionTransfer, input, env)
	if err != nil || second != first || countTable(t, s.f, "hcm_per_archive_map") != 1 {
		t.Fatalf("同号重放未返回原结果：%v %s / %s", err, second, first)
	}
}

// failSourceFile 破坏旧源登记，阻止任何实际迁出处理。
func failSourceFile(t *testing.T, f *maintFixture, fileID int64) {
	t.Helper()
	if _, err := f.db.MaintenanceSQL().ExecContext(t.Context(),
		`UPDATE files SET content_hash=repeat('c',64) WHERE tenant_id=$1 AND id=$2`, f.tenantID, fileID); err != nil {
		t.Fatal(err)
	}
}

// TestMaintConversionSameKeyChangedRejected 同号换清单直接拒绝且不迁出第二件。
func TestMaintConversionSameKeyChangedRejected(t *testing.T) {
	s := newG1State(t)
	_, keyA, itemA := s.addPiece(fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a"}, []byte("synthetic-change-a"))
	_, keyB, itemB := s.addPiece(fileSeed{rowID: 85, fileID: 28, revisionID: 102, slot: "PER_b"}, []byte("synthetic-change-b"))
	env := g1ExecEnv(s)
	if _, err := s.call(runConversionTransfer, s.transfer(itemA), env); err != nil {
		t.Fatal("首次迁出失败", err)
	}
	changed := s.transfer(itemB)
	if _, err := s.call(runConversionTransfer, changed, env); err == nil {
		t.Fatal("同请求号换清单仍被接受")
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 1 || !fileExists(s.root+"/"+keyB) || fileExists(s.root+"/"+keyA) {
		t.Fatal("换参拒绝前已迁出或旧件状态异常")
	}
}

// TestMaintConversionEventsSeparateFieldEdition 同记录不同字段和版本的分件历史必须分开。
func TestMaintConversionEventsSeparateFieldEdition(t *testing.T) {
	s := newG1State(t)
	run := conversionExecution{ctx: s.f.ctx, db: s.f.db, requestKey: "conv-separate",
		actor: maintActor{UserID: s.f.adminID, MembershipID: uint32(s.f.memberID), BindingID: s.f.preparerID, TenantID: s.f.tenantID, BookID: s.f.bookID}}
	base := migrations.PERPiece{Tenant: s.f.tenantID, Book: s.f.bookID, Kind: "FILE", Row: 84, Command: 1}
	first := migrations.PERConversion{Piece: base}
	first.Piece.Field, first.Piece.Edition = "ID", 1
	second := migrations.PERConversion{Piece: base}
	second.Piece.Field, second.Piece.Edition = "NAME", 2
	if run.record(first) != nil || run.record(second) != nil {
		t.Fatal("登记分件历史失败")
	}
	if countEvents(t, s.f, "PER_CONVERSION_TRANSFER") != 2 {
		t.Fatal("不同字段和版本的分件历史被合并")
	}
}

// TestMaintKeyResealReplayOriginal 同号同参数重封只回原结果，不再处理剩余旧版。
func TestMaintKeyResealReplayOriginal(t *testing.T) {
	s := newG2State(t, "ID", 2)
	first := s.resealOnce(t, "reseal-replay", 1)
	if first.Resealed != 1 || first.Done || first.Remaining != 1 {
		t.Fatalf("首次重封回执异常：%+v", first)
	}
	second := s.resealOnce(t, "reseal-replay", 1)
	if second != first || countRowsVersion(t, s.f, 1) != 1 || countRowsVersion(t, s.f, 2) != 1 {
		t.Fatalf("同号重封重跑继续处理或结果不同：%+v", second)
	}
}

// TestMaintKeyResealSameKeyChangedRejected 同号改批次参数直接拒绝且不处理剩余行。
func TestMaintKeyResealSameKeyChangedRejected(t *testing.T) {
	s := newG2State(t, "ID", 2)
	if first := s.resealOnce(t, "reseal-change", 1); first.Resealed != 1 {
		t.Fatalf("首次重封异常：%+v", first)
	}
	input := s.resealInput(2)
	input.RequestKey = "reseal-change"
	if _, err := s.call(runKeyReseal, input, s.f.preparerPwd, s.env); err == nil {
		t.Fatal("同请求号改参数仍被接受")
	}
	if countRowsVersion(t, s.f, 1) != 1 || countRowsVersion(t, s.f, 2) != 1 {
		t.Fatal("换参拒绝前仍处理了旧版行")
	}
}

// TestMaintKeyResealResumeAccumulates 中断后同号续跑完成时累计本轮已处理数量。
func TestMaintKeyResealResumeAccumulates(t *testing.T) {
	s := newG2State(t, "ID", 2)
	saved := corruptSecondSecret(t, s)
	input := s.resealInput(2)
	input.RequestKey = "reseal-resume"
	if _, err := s.call(runKeyReseal, input, s.f.preparerPwd, s.env); err == nil || countRowsVersion(t, s.f, 1) != 1 {
		t.Fatal("首次中断未保留一件进度")
	}
	restoreSecret(t, s, saved)
	out, err := s.call(runKeyReseal, input, s.f.preparerPwd, s.env)
	var got keyResealReceipt
	// 续跑必须把中断前已提交的一件计入，完成后旧版清空。
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || got.Resealed != 2 || !got.Done || got.Remaining != 0 {
		t.Fatalf("续跑未如实累计：%v %s", err, out)
	}
	if countRowsVersion(t, s.f, 1) != 0 || countRowsVersion(t, s.f, 2) != 2 {
		t.Fatal("续跑后旧版行未清完")
	}
}

// corruptSecondSecret 损坏第二件密文并返回原值，模拟批中失败。
func corruptSecondSecret(t *testing.T, s g2State) []byte {
	t.Helper()
	row, err := s.f.db.Client.HcmPerSecret.Get(s.f.ctx, s.secrets.oldIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	saved := append([]byte(nil), (*row.Cipher)...)
	s.f.db.Client.HcmPerSecret.UpdateOneID(row.ID).SetCipher([]byte{1, 2, 3}).ExecX(s.f.ctx)
	return saved
}

// restoreSecret 恢复被模拟损坏的密文行。
func restoreSecret(t *testing.T, s g2State, saved []byte) {
	t.Helper()
	if err := s.f.db.Client.HcmPerSecret.UpdateOneID(s.secrets.oldIDs[1]).SetCipher(saved).Exec(s.f.ctx); err != nil {
		t.Fatal(err)
	}
}

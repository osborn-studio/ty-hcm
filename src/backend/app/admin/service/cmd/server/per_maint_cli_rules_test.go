// 用编译出的服务程序覆盖本轮新增规则：同号幂等、退役只读回读、跨账套、原指令未完成、夹带公钥、缺到期日和游标剩余。
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// cliG1State 保存编译程序迁出场景的夹具、材料根和围栏。
type cliG1State struct {
	f     *maintFixture // 隔离夹具。
	root  string        // 私有材料根。
	fence fenceInput    // 冻结围栏。
	vault string        // 单版密钥文件。
}

// newCLIG1 建立编译程序用的迁出现场。
func newCLIG1(t *testing.T, runner cliRunner) cliG1State {
	t.Helper()
	f := newCLIFixture(t, runner.dsn)
	return cliG1State{f: f, root: t.TempDir(), fence: f.fence(t), vault: writeMaintVault(t, maintVaultRows([2]any{"ID", int32(1)}))}
}

// seed 建立一份合成旧附件。
func (s cliG1State) seed(t *testing.T, seed fileSeed) (migrations.PERPiece, string) {
	t.Helper()
	seed.root = s.root
	return s.f.seedFilePiece(t, seed)
}

// transfer 用同一签发方签署清单并给出执行环境。
func (s cliG1State) transfer(t *testing.T, key string, pieces ...migrations.PERPiece) (conversionTransferInput, map[string]string) {
	t.Helper()
	in := conversionTransferInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: key, Items: s.f.signItems(t, s.fence, pieces...)}
	env := map[string]string{"PLAT_PER_MATERIAL_DIR": s.root, "PLAT_PER_KEYS_FILE": s.vault, "PLAT_PER_SIGN_KEY": s.f.signKey, "PLAT_PER_MAINT_EXECUTE": "1"}
	return in, env
}

// run 执行一次迁出子进程。
func (s cliG1State) run(t *testing.T, runner cliRunner, in any, env map[string]string) cliResult {
	t.Helper()
	return runner.run(t, cliInvocation{command: "per-conversion-transfer", input: in, password: s.f.preparerPwd, env: env})
}

// cliReplayTransfer 同号同内容只回原结果，同号换内容拒绝。
func cliReplayTransfer(t *testing.T, runner cliRunner) {
	s := newCLIG1(t, runner)
	pieceA, _ := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-replay-a")})
	pieceB, keyB := s.seed(t, fileSeed{rowID: 85, fileID: 28, revisionID: 102, slot: "PER_b", raw: []byte("synthetic-cli-replay-b")})
	// 两件由同一签发方签署，首单只含第一件。
	call := cliReplayCall{s: s, keyB: keyB}
	call.signed, call.env = s.transfer(t, "cli-replay", pieceA, pieceB)
	in := call.signed
	in.Items = call.signed.Items[:1]
	first := s.run(t, runner, in, call.env)
	// 破坏第一件源登记：重放若再进入迁出必然失败。
	failSourceFile(t, s.f, pieceA.File)
	if first.err != nil {
		t.Fatalf("首次迁出失败：%v %s", first.err, first.stderr)
	}
	second := s.run(t, runner, in, call.env)
	if second.err != nil || second.stdout != first.stdout || countTable(t, s.f, "hcm_per_archive_map") != 1 ||
		countEvents(t, s.f, maintConversionRequestAction) != 2 {
		t.Fatalf("同号重放未回原结果或重复登记：%v %s / %s", second.err, second.stdout, first.stdout)
	}
	cliChangedManifest(t, runner, call)
}

// cliReplayCall 保存同号重放场景的两件已签清单、执行环境和第二件旧件键。
type cliReplayCall struct {
	s      cliG1State              // 迁出现场。
	signed conversionTransferInput // 两件已签清单。
	env    map[string]string       // 执行环境。
	keyB   string                  // 第二件旧件键。
}

// cliChangedManifest 同一请求号只换清单内容必须拒绝，且不迁出第二件。
func cliChangedManifest(t *testing.T, runner cliRunner, call cliReplayCall) {
	t.Helper()
	changed := call.signed
	changed.Items = call.signed.Items[1:]
	if res := call.s.run(t, runner, changed, call.env); res.err == nil ||
		countTable(t, call.s.f, "hcm_per_archive_map") != 1 || !fileExists(call.s.root+"/"+call.keyB) {
		t.Fatalf("同号换内容仍被接受或已迁出第二件：%v %s", res.err, res.stdout)
	}
}

// cliReplayReseal 同号同参数重封只回原结果，同号改参数拒绝。
func cliReplayReseal(t *testing.T, runner cliRunner) {
	s := newCLIG2(t, runner)
	reseal := keyResealInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: "cli-reseal-replay",
		TenantID: s.f.tenantID, Item: "ID", OldVersion: 1, BatchSize: 1}
	first := s.run(t, runner, reseal)
	second := s.run(t, runner, reseal)
	if first.err != nil || second.err != nil || second.stdout != first.stdout || countRowsVersion(t, s.f, 1) != 1 ||
		countEvents(t, s.f, maintResealAction) != 2 {
		t.Fatalf("同号重封重跑继续处理或结果不同：%v %s / %v %s", first.err, first.stdout, second.err, second.stdout)
	}
	// 同一请求号改批次参数必须拒绝，剩余旧行不得被处理。
	reseal.BatchSize = 2
	if res := s.run(t, runner, reseal); res.err == nil || countRowsVersion(t, s.f, 1) != 1 {
		t.Fatalf("同号改参数仍被接受或处理了剩余行：%v %s", res.err, res.stdout)
	}
}

// cliCursorRemaining 游标跳过更早旧版行时不得误报完成。
func cliCursorRemaining(t *testing.T, runner cliRunner) {
	s := newCLIG2(t, runner)
	reseal := keyResealInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: "cli-cursor",
		TenantID: s.f.tenantID, Item: "ID", OldVersion: 1, BatchSize: 10, AfterID: s.secrets.oldIDs[0]}
	res := s.run(t, runner, reseal)
	var raw map[string]any
	// 只处理较后一行时更早的旧版行仍在，回执不得报完成。
	if res.err != nil || json.Unmarshal([]byte(res.stdout), &raw) != nil || raw["done"] != false || raw["remaining"] != float64(1) {
		t.Fatalf("游标跳过旧行仍误报完成：%v %s", res.err, res.stdout)
	}
	if countRowsVersion(t, s.f, 1) != 1 {
		t.Fatal("游标重封处理了范围外的旧行")
	}
}

// cliRetireReadOnly 已退役旧版不带执行开关时回读已退役且不报错。
func cliRetireReadOnly(t *testing.T, runner cliRunner) {
	s := newCLIG2(t, runner)
	reseal := keyResealInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: "cli-retire-readonly",
		TenantID: s.f.tenantID, Item: "ID", OldVersion: 1, BatchSize: 10}
	if res := s.run(t, runner, reseal); res.err != nil {
		t.Fatalf("重封失败：%v %s", res.err, res.stderr)
	}
	retire := keyRetireInput{Username: s.f.checker.Username, BookID: s.f.bookID, RequestKey: "cli-retire-readonly",
		TenantID: s.f.tenantID, Item: "ID", OldVersion: 1, Backup: backupInput{Verified: true, TenantID: s.f.tenantID, Item: "ID", OldVersion: 1, EvidenceRef: "backup-cli"}}
	if res := s.run(t, runner, retire); res.err != nil || !strings.Contains(res.stdout, `"retired":true`) {
		t.Fatalf("退役失败：%v %s", res.err, res.stderr)
	}
	// 去掉执行开关再跑同一输入：只读回读已退役，不追加历史。
	ready := map[string]string{"PLAT_PER_MATERIAL_DIR": s.root, "PLAT_PER_KEYS_FILE": s.secrets.keyFile}
	res := runner.run(t, cliInvocation{command: "per-key-retire", input: retire, password: s.f.checkerPwd, env: ready})
	if res.err != nil || !strings.Contains(res.stdout, `"retired":true`) || strings.Contains(res.stdout, `"executed":true`) ||
		countEvents(t, s.f, "PER_RETIRE") != 1 {
		t.Fatalf("只读未回读已退役或改写历史：%v %s", res.err, res.stdout)
	}
}

// cliForeignBook 来源账套与登录选账不一致的清单件被拒且不迁出。
func cliForeignBook(t *testing.T, runner cliRunner) {
	s := newCLIG1(t, runner)
	other := s.f.secondBook(t)
	piece, key := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-book"), bookID: other.ID})
	in, env := s.transfer(t, "cli-book", piece)
	res := s.run(t, runner, in, env)
	if res.err == nil || !strings.Contains(res.stdout, `"reason":"BOOK"`) || countTable(t, s.f, "hcm_per_archive_map") != 0 ||
		!fileExists(s.root+"/"+key) {
		t.Fatalf("跨账套清单未被按账套拒绝：%v %s", res.err, res.stdout)
	}
}

// cliUnfinishedCommand 来源指令未完成的旧件被拒且不迁出。
func cliUnfinishedCommand(t *testing.T, runner cliRunner) {
	s := newCLIG1(t, runner)
	piece, key := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-cmd"), commandOutcome: "ACCEPTED"})
	in, env := s.transfer(t, "cli-command", piece)
	res := s.run(t, runner, in, env)
	if res.err == nil || !strings.Contains(res.stdout, `"reason":"SOURCE"`) || countTable(t, s.f, "hcm_per_archive_map") != 0 ||
		!fileExists(s.root+"/"+key) {
		t.Fatalf("原指令未完成的旧件未被拒绝：%v %s", res.err, res.stdout)
	}
}

// cliManifestPublicKey 清单夹带公钥字段时被严格解码拒绝，零写入。
func cliManifestPublicKey(t *testing.T, runner cliRunner) {
	s := newCLIG1(t, runner)
	piece, key := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-pub")})
	in, env := s.transfer(t, "cli-public-key", piece)
	// 把签发公钥塞进清单件，输入文件只应剩公钥环境变量。
	body, err := json.Marshal(in.Items[0])
	var raw map[string]any
	if err != nil || json.Unmarshal(body, &raw) != nil {
		t.Fatal("编码清单失败")
	}
	raw["publicKey"] = s.f.signKey
	tampered := map[string]any{"username": in.Username, "bookId": strconv.FormatInt(in.BookID, 10), "requestKey": in.RequestKey, "items": []any{raw}}
	res := s.run(t, runner, tampered, env)
	if res.err == nil || countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(s.root+"/"+key) {
		t.Fatalf("清单夹带公钥仍被接受或发生写入：%v %s", res.err, res.stderr)
	}
}

// cliDueMissing 清单未写到期日时列出被拒件，不用默认值。
func cliDueMissing(t *testing.T, runner cliRunner) {
	s := newCLIG1(t, runner)
	piece, key := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-nodue")})
	in, env := s.transfer(t, "cli-due", piece)
	in.Items[0].Conversion.Piece.Due = ""
	res := s.run(t, runner, in, env)
	if res.err == nil || !strings.Contains(res.stdout, `"reason":"DUE"`) || countTable(t, s.f, "hcm_per_archive_map") != 0 ||
		!fileExists(s.root+"/"+key) {
		t.Fatalf("缺少到期日未被列出拒绝：%v %s", res.err, res.stdout)
	}
}

// cliScenarioRequestRules 依次覆盖本轮新增的请求规则。
func cliScenarioRequestRules(t *testing.T, runner cliRunner) {
	cases := []struct {
		name string                      // 子场景名。
		run  func(*testing.T, cliRunner) // 子场景。
	}{
		{"同号迁出重放", cliReplayTransfer}, {"同号重封重放", cliReplayReseal}, {"游标剩余", cliCursorRemaining},
		{"退役只读回读", cliRetireReadOnly}, {"跨账套清单", cliForeignBook}, {"原指令未完成", cliUnfinishedCommand},
		{"清单夹带公钥", cliManifestPublicKey}, {"缺少到期日", cliDueMissing}, {"签发公钥不符", cliSignerKey},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.run(t, runner) })
	}
}

// cliG2State 保存编译程序密钥场景的夹具、旧密文和执行环境。
type cliG2State struct {
	f       *maintFixture     // 隔离夹具。
	secrets seededSecrets     // 旧版密文和双版密钥文件。
	root    string            // 私有材料根。
	env     map[string]string // 执行环境。
}

// newCLIG2 建立两件旧版密文和登记任务的编译程序现场。
func newCLIG2(t *testing.T, runner cliRunner) cliG2State {
	t.Helper()
	f := newCLIFixture(t, runner.dsn)
	root := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", root)
	secrets := f.seedOldSecrets(t, "ID", 2)
	f.seedRetireTask(t, "ID", 1, f.preparerID)
	return cliG2State{f: f, secrets: secrets, root: root,
		env: map[string]string{"PLAT_PER_MATERIAL_DIR": root, "PLAT_PER_KEYS_FILE": secrets.keyFile, "PLAT_PER_MAINT_EXECUTE": "1"}}
}

// run 按输入类型执行一次重封或退役子进程，退役用核对人账号。
func (s cliG2State) run(t *testing.T, runner cliRunner, in any) cliResult {
	t.Helper()
	command, password := "per-key-reseal", s.f.preparerPwd
	if _, ok := in.(keyRetireInput); ok {
		command, password = "per-key-retire", s.f.checkerPwd
	}
	return runner.run(t, cliInvocation{command: command, input: in, password: password, env: s.env})
}

// cliSignerKey 部署公钥缺失或不符时拒绝迁出，避免只信清单自带公钥。
func cliSignerKey(t *testing.T, runner cliRunner) {
	s := newCLIG1(t, runner)
	piece, key := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-signer")})
	in, env := s.transfer(t, "cli-signer", piece)
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	// 未部署公钥、部署另一把公钥两种环境都必须拒绝。
	for _, sign := range []string{"", signPub(other)} {
		env["PLAT_PER_SIGN_KEY"] = sign
		if res := s.run(t, runner, in, env); res.err == nil || countTable(t, s.f, "hcm_per_archive_map") != 0 || !fileExists(s.root+"/"+key) {
			t.Fatalf("签发公钥缺失或不符仍被接受：%v %s", res.err, res.stderr)
		}
	}
}

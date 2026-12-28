// 用编译出的服务程序在独立 plat_dev 专库走完整维护流程，只允许显式测试库。
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/migrate"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERMaintenanceCLIProcess 以真实二进制覆盖正常、中断重入、清单被改、核账不符、同一人自核和请求规则。
func TestPERMaintenanceCLIProcess(t *testing.T) {
	dsn := os.Getenv("PLAT_MAINT_CLI_DSN")
	if dsn == "" || os.Getenv("PLAT_MAINT_CLI_RESET") != "1" {
		t.Skip("需显式提供独立 plat_dev 测试连接并允许重置")
	}
	checkCLITarget(t, dsn)
	prepareCLIDatabase(t, dsn)
	runner := cliRunner{dsn: dsn, bin: buildCLIBinary(t)}
	// 各场景独立重置隔离模式并使用同一真实程序。
	t.Run("正常", func(t *testing.T) { cliScenarioNormal(t, runner) })
	t.Run("中断重入", func(t *testing.T) { cliScenarioResume(t, runner) })
	t.Run("清单被改", func(t *testing.T) { cliScenarioTampered(t, runner) })
	t.Run("核账不符", func(t *testing.T) { cliScenarioReconcile(t, runner) })
	t.Run("同一人自核", func(t *testing.T) { cliScenarioSelfCheck(t, runner) })
	t.Run("请求规则", func(t *testing.T) { cliScenarioRequestRules(t, runner) })
}

// buildCLIBinary 只在测试临时目录编译本轮 cmd/server 程序。
func buildCLIBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "admin-server")
	build := exec.Command("go", "build", "-mod=readonly", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译维护程序失败：%v %s", err, out)
	}
	return bin
}

// cliRunner 固定本轮程序路径和独立测试连接。
type cliRunner struct {
	bin string // 编译出的服务程序。
	dsn string // 本轮 plat_dev 连接，只在子进程环境传递。
}

// cliInvocation 是一次子进程维护命令的完整输入。
type cliInvocation struct {
	command  string            // 分发命令名。
	input    any               // 私有命令文件内容。
	password string            // 管道登录口令。
	env      map[string]string // 额外受控环境。
}

// cliResult 保存一次维护程序的退出状态和最小输出。
type cliResult struct {
	stdout string // 标准输出回执。
	stderr string // 只含固定分类的标准错误。
	err    error  // 非零退出时非空。
}

// checkCLITarget 只接受本机 plat_dev 的非共享端口，防止误清其他环境。
func checkCLITarget(t *testing.T, dsn string) {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/plat_dev" {
		t.Fatal("CLI 测试只允许本机 plat_dev 专库")
	}
	switch u.Port() {
	case "", "55488", "55647", "7788", "5666", "15432":
		t.Fatal("CLI 测试端口不是本轮独立测试端口")
	}
}

// prepareCLIDatabase 只在本轮允许重置的 plat_dev 清空遗留公共模式并恢复默认搜索路径。
func prepareCLIDatabase(t *testing.T, dsn string) {
	t.Helper()
	u, _ := url.Parse(dsn)
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err = raw.Exec(`DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal("清理维护测试公共模式失败", err)
	}
	// 每个场景再通过会话数据库搜索路径隔离到各自随机模式。
	if _, err = raw.Exec(`ALTER DATABASE "` + strings.TrimPrefix(u.Path, "/") + `" SET search_path TO "$user", public`); err != nil {
		t.Fatal("恢复维护测试默认搜索路径失败", err)
	}
}

// cliSchemaEnv 描述一个本轮独立模式及其连接清理。
type cliSchemaEnv struct {
	schema string // 随机模式名。
	dbName string // plat_dev 数据库名。
}

// newCLIFixture 在独立随机模式建立真实结构，并把数据库搜索路径限定在该模式。
func newCLIFixture(t *testing.T, dsn string) *maintFixture {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("维护测试连接无效")
	}
	env := cliSchemaEnv{schema: "maint_" + strings.ToLower(rand.Text()), dbName: strings.TrimPrefix(u.Path, "/")}
	openCLISchema(t, dsn, env)
	// 每个场景只操作本轮随机模式，结束后移除。
	sys := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.Open(sys, dsn)
	if err != nil {
		t.Fatal("打开维护测试库失败")
	}
	t.Cleanup(func() {
		db.Close()
		dropCLISchema(t, dsn, env.schema)
	})
	f := &maintFixture{db: db, ctx: sys}
	f.seedBootstrap(t)
	f.seedChecker(t)
	return f
}

// openCLISchema 建立随机模式、设置数据库搜索路径并安装真实结构。
func openCLISchema(t *testing.T, dsn string, env cliSchemaEnv) {
	t.Helper()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("连接维护测试库失败")
	}
	ctx := context.Background()
	// 模式名由随机文本生成并安全引用。
	create := "CREATE SCHEMA " + pq.QuoteIdentifier(env.schema)
	alter := "ALTER DATABASE " + pq.QuoteIdentifier(env.dbName) + " SET search_path TO " + pq.QuoteIdentifier(env.schema) + ", public"
	if _, err = raw.ExecContext(ctx, create+"; "+alter); err != nil {
		_ = raw.Close()
		t.Fatal("准备维护测试模式失败", err)
	}
	if err = prepareInSchema(ctx, raw, env.schema); err != nil {
		_ = raw.Close()
		t.Fatal("准备维护测试结构失败", err)
	}
	_ = raw.Close()
}

// prepareInSchema 在单一连接上固定本轮模式并执行与启动相同的安装顺序。
func prepareInSchema(ctx context.Context, raw *sql.DB, schema string) error {
	raw.SetMaxOpenConns(1)
	if _, err := raw.ExecContext(ctx, "SET search_path TO "+pq.QuoteIdentifier(schema)+", public"); err != nil {
		return err
	}
	if err := migrations.CreatePERCompatible(ctx, migrate.NewSchema(entsql.OpenDB(dialect.Postgres, raw))); err != nil {
		return err
	}
	return migrations.Apply(ctx, raw)
}

// dropCLISchema 只移除本轮随机模式，不清理其他记录。
func dropCLISchema(t *testing.T, dsn, schema string) {
	t.Helper()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		return
	}
	defer func() { _ = raw.Close() }()
	_, _ = raw.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+pq.QuoteIdentifier(schema)+" CASCADE")
}

// run 写私有输入文件并通过真实管道输入口令执行一次子进程命令。
func (r cliRunner) run(t *testing.T, inv cliInvocation) cliResult {
	t.Helper()
	path := writeMaintInput(t, inv.input)
	values := map[string]string{"PLAT_DSN": r.dsn, "PLAT_PER_TRIAL_FILE": path, "PLAT_PER_TRANSFER_FILE": path,
		"PLAT_PER_RESEAL_FILE": path, "PLAT_PER_RETIRE_FILE": path}
	for k, v := range inv.env {
		values[k] = v
	}
	return r.execute(t, inv.command, values, inv.password)
}

// execute 在限定环境中启动程序，只回传状态和最小输出。
func (r cliRunner) execute(t *testing.T, command string, env map[string]string, password string) cliResult {
	t.Helper()
	cmd := exec.Command(r.bin, command)
	cmd.Env = append(os.Environ(), mapToEnv(env)...)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal("创建子进程口令管道失败")
	}
	cmd.Stdin = reader
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// 启动失败时不留下仍打开的管道。
	if err = cmd.Start(); err != nil {
		_ = reader.Close()
		t.Fatal("启动维护程序失败", err)
	}
	_, _ = writer.WriteString(password + "\n")
	_ = writer.Close()
	err = cmd.Wait()
	_ = reader.Close()
	return r.checkedResult(t, cliResult{stdout: stdout.String(), stderr: stderr.String(), err: err}, password)
}

// checkedResult 禁止口令出现在子进程输出中。
func (r cliRunner) checkedResult(t *testing.T, res cliResult, password string) cliResult {
	t.Helper()
	if strings.Contains(res.stderr, password) || strings.Contains(res.stdout, password) {
		t.Fatal("维护程序输出包含口令")
	}
	return res
}

// mapToEnv 转成环境变量列表；调用方保证键来自测试常量。
func mapToEnv(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for k, v := range values {
		out = append(out, k+"="+v)
	}
	return out
}

// signItems 用测试侧独立私钥逐件签发清单，输入文件只含公钥和签名。
func (f *maintFixture) signItems(t *testing.T, fence fenceInput, pieces ...migrations.PERPiece) []signedConversionInput {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f.signKey = signPub(private)
	out := make([]signedConversionInput, 0, len(pieces))
	for _, piece := range pieces {
		out = append(out, signConversion(t, f.conversionInputOf(t, piece, fence), private))
	}
	return out
}

// countItemVersion 按用途和密钥版本统计密文行数，避免混入其他维护范围。
func countItemVersion(t *testing.T, f *maintFixture, item string, version int32) int {
	t.Helper()
	n, err := f.db.Client.HcmPerSecret.Query().Where(s.Item(item), s.KeyVersion(version)).Count(f.ctx)
	if err != nil {
		t.Fatal("统计指定用途密文失败")
	}
	return n
}

// cliNormalG1State 保存正常场景的转换现场。
type cliNormalG1State struct {
	f     *maintFixture       // 隔离夹具。
	root  string              // 私有材料根。
	vault string              // 单版密钥文件。
	piece migrations.PERPiece // 合成旧附件。
	key   string              // 旧件键。
}

// newCLINormalG1 建立正常场景的转换迁移现场。
func newCLINormalG1(t *testing.T, runner cliRunner) cliNormalG1State {
	t.Helper()
	f := newCLIFixture(t, runner.dsn)
	root := t.TempDir()
	raw := []byte("synthetic-cli-normal")
	piece, key := f.seedFilePiece(t, fileSeed{root: root, rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: raw})
	return cliNormalG1State{f: f, root: root, vault: writeMaintVault(t, maintVaultRows([2]any{"ID", int32(1)})), piece: piece, key: key}
}

// normalG1 走通只读试算、默认不写和受控迁出。
func cliNormalG1(t *testing.T, runner cliRunner, s cliNormalG1State) {
	t.Helper()
	fence := s.f.fence(t)
	// 试算只输出既有回执，不落任何转换数据。
	trial := runner.run(t, cliInvocation{command: "per-conversion-trial", input: conversionTrialInput{Username: s.f.preparer.Username,
		BookID: s.f.bookID, RequestKey: "cli-trial", TenantID: s.f.tenantID, Fence: fence}, password: s.f.preparerPwd,
		env: map[string]string{"PLAT_PER_MATERIAL_DIR": s.root}})
	if trial.err != nil || !strings.Contains(trial.stdout, `"Tenant":1`) {
		t.Fatalf("二进制试算失败：%v %s", trial.err, trial.stderr)
	}
	cliNormalG1Transfer(t, runner, s, fence)
}

// cliNormalG1Transfer 先验证默认不写，再按执行开关迁出一件。
func cliNormalG1Transfer(t *testing.T, runner cliRunner, s cliNormalG1State, fence fenceInput) {
	t.Helper()
	transfer := conversionTransferInput{Username: s.f.preparer.Username, BookID: s.f.bookID, RequestKey: "cli-transfer",
		Items: s.f.signItems(t, fence, s.piece)}
	res := runner.run(t, cliInvocation{command: "per-conversion-transfer", input: transfer, password: s.f.preparerPwd,
		env: map[string]string{"PLAT_PER_MATERIAL_DIR": s.root, "PLAT_PER_KEYS_FILE": s.vault, "PLAT_PER_SIGN_KEY": s.f.signKey}})
	if res.err != nil || !strings.Contains(res.stdout, `"executed":false`) || countTable(t, s.f, "hcm_per_archive_map") != 0 {
		t.Fatalf("默认不写流程异常：%v %s", res.err, res.stdout)
	}
	// 显式开关后才写映射并清理受控旧件。
	env := map[string]string{"PLAT_PER_MATERIAL_DIR": s.root, "PLAT_PER_KEYS_FILE": s.vault, "PLAT_PER_SIGN_KEY": s.f.signKey, "PLAT_PER_MAINT_EXECUTE": "1"}
	if res = runner.run(t, cliInvocation{command: "per-conversion-transfer", input: transfer, password: s.f.preparerPwd, env: env}); res.err != nil {
		t.Fatalf("二进制迁出失败：%v %s", res.err, res.stderr)
	}
	if countTable(t, s.f, "hcm_per_archive_map") != 1 || fileExists(filepath.Join(s.root, s.key)) {
		t.Fatal("二进制迁出未落映射或未清旧件")
	}
}

// cliNormalG2 走通准备人分批重封和独立核对人退役。
func cliNormalG2(t *testing.T, runner cliRunner, f *maintFixture) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", root)
	secrets := f.seedOldSecrets(t, "PHONE", 2)
	f.seedRetireTask(t, "PHONE", 1, f.preparerID)
	env := map[string]string{"PLAT_PER_MATERIAL_DIR": root, "PLAT_PER_KEYS_FILE": secrets.keyFile, "PLAT_PER_MAINT_EXECUTE": "1"}
	cliNormalG2Reseal(t, runner, f, env)
	cliNormalG2Retire(t, runner, f, env)
}

// cliNormalG2Reseal 验证两批续跑，每批只处理指定件数。
func cliNormalG2Reseal(t *testing.T, runner cliRunner, f *maintFixture, env map[string]string) {
	t.Helper()
	reseal := keyResealInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-reseal", TenantID: f.tenantID,
		Item: "PHONE", OldVersion: 1, BatchSize: 1}
	res := runner.run(t, cliInvocation{command: "per-key-reseal", input: reseal, password: f.preparerPwd, env: env})
	if res.err != nil || countItemVersion(t, f, "PHONE", 1) != 1 || countItemVersion(t, f, "PHONE", 2) != 1 {
		t.Fatalf("二进制第一批重封异常：%v %s", res.err, res.stderr)
	}
	// 第二批从头重扫只处理剩余旧版。
	reseal.RequestKey = "cli-reseal-2"
	res = runner.run(t, cliInvocation{command: "per-key-reseal", input: reseal, password: f.preparerPwd, env: env})
	if res.err != nil || countItemVersion(t, f, "PHONE", 1) != 0 || countItemVersion(t, f, "PHONE", 2) != 2 {
		t.Fatalf("二进制续跑重封异常：%v %s", res.err, res.stderr)
	}
}

// cliNormalG2Retire 由独立核对人完成核账后退旧钥。
func cliNormalG2Retire(t *testing.T, runner cliRunner, f *maintFixture, env map[string]string) {
	t.Helper()
	retire := keyRetireInput{Username: f.checker.Username, BookID: f.bookID, RequestKey: "cli-retire", TenantID: f.tenantID,
		Item: "PHONE", OldVersion: 1, Backup: backupInput{Verified: true, TenantID: f.tenantID, Item: "PHONE", OldVersion: 1, EvidenceRef: "backup-cli"}}
	res := runner.run(t, cliInvocation{command: "per-key-retire", input: retire, password: f.checkerPwd, env: env})
	if res.err != nil || countEvents(t, f, "PER_RETIRE") != 1 || !strings.Contains(res.stdout, `"retired":true`) {
		t.Fatalf("二进制退役异常：%v %s", res.err, res.stderr)
	}
}

// cliScenarioNormal 覆盖 G1 试算迁出和 G2 分批重封退役。
func cliScenarioNormal(t *testing.T, runner cliRunner) {
	s := newCLINormalG1(t, runner)
	cliNormalG1(t, runner, s)
	cliNormalG2(t, runner, s.f)
}

// cliResumeG1State 保存 G1 中断场景的两件旧附件现场。
type cliResumeG1State struct {
	f        *maintFixture           // 隔离夹具。
	root     string                  // 私有材料根。
	transfer conversionTransferInput // 同单重跑清单。
	env      map[string]string       // 执行环境。
	keyB     string                  // 第二件旧件键。
	rawB     []byte                  // 第二件原字节。
}

// newCLIResumeG1 建立两份旧附件和同一份签名清单。
func newCLIResumeG1(t *testing.T, runner cliRunner, f *maintFixture) cliResumeG1State {
	t.Helper()
	fence := f.fence(t)
	root := t.TempDir()
	rawB := []byte("synthetic-cli-b")
	pieceA, _ := f.seedFilePiece(t, fileSeed{root: root, rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-a")})
	pieceB, keyB := f.seedFilePiece(t, fileSeed{root: root, rowID: 85, fileID: 28, revisionID: 102, slot: "PER_b", raw: rawB})
	// 清单只含公钥和签名，由独立测试签发方生成。
	transfer := conversionTransferInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-resume-transfer",
		Items: f.signItems(t, fence, pieceA, pieceB)}
	vault := writeMaintVault(t, maintVaultRows([2]any{"ID", int32(1)}))
	return cliResumeG1State{f: f, root: root, transfer: transfer, keyB: keyB, rawB: rawB,
		env: map[string]string{"PLAT_PER_MATERIAL_DIR": root, "PLAT_PER_KEYS_FILE": vault, "PLAT_PER_SIGN_KEY": f.signKey, "PLAT_PER_MAINT_EXECUTE": "1"}}
}

// cliResumeG1 覆盖 G1 逐件中断后同单重跑。
func cliResumeG1(t *testing.T, runner cliRunner, s cliResumeG1State) {
	t.Helper()
	if err := os.Remove(filepath.Join(s.root, s.keyB)); err != nil {
		t.Fatal(err)
	}
	// 第二件缺失让第一件提交后整轮失败。
	if res := runner.run(t, cliInvocation{command: "per-conversion-transfer", input: s.transfer, password: s.f.preparerPwd, env: s.env}); res.err == nil || countTable(t, s.f, "hcm_per_archive_map") != 1 {
		t.Fatalf("G1 中断未留下已提交第一件：%v %s", res.err, res.stderr)
	}
	if err := os.WriteFile(filepath.Join(s.root, s.keyB), s.rawB, 0600); err != nil {
		t.Fatal(err)
	}
	// 补齐源后同单重跑只完成剩余一件。
	if res := runner.run(t, cliInvocation{command: "per-conversion-transfer", input: s.transfer, password: s.f.preparerPwd, env: s.env}); res.err != nil || countTable(t, s.f, "hcm_per_archive_map") != 2 {
		t.Fatalf("G1 重跑未接着完成：%v %s", res.err, res.stderr)
	}
}

// cliResumeG2State 保存 G2 中断场景的损坏密文和重封输入。
type cliResumeG2State struct {
	f      *maintFixture     // 隔离夹具。
	reseal keyResealInput    // 同范围重封输入。
	env    map[string]string // 执行环境。
	saved  []byte            // 第二件原密文，修复后恢复。
	itemID int64             // 待修复的旧密文行。
}

// newCLIResumeG2 写入两件旧版密文并故意损坏第二件。
func newCLIResumeG2(t *testing.T, f *maintFixture) cliResumeG2State {
	t.Helper()
	root := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", root)
	secrets := f.seedOldSecrets(t, "PHONE", 2)
	f.seedRetireTask(t, "PHONE", 1, f.preparerID)
	// 只损坏第二件密文，确保第一件正常提交后中断。
	orig, err := f.db.Client.HcmPerSecret.Get(f.ctx, secrets.oldIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	saved := append([]byte(nil), (*orig.Cipher)...)
	f.db.Client.HcmPerSecret.UpdateOneID(secrets.oldIDs[1]).SetCipher([]byte{1, 2, 3}).ExecX(f.ctx)
	reseal := keyResealInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-resume-reseal",
		TenantID: f.tenantID, Item: "PHONE", OldVersion: 1, BatchSize: 2}
	return cliResumeG2State{f: f, reseal: reseal, saved: saved, itemID: secrets.oldIDs[1],
		env: map[string]string{"PLAT_PER_MATERIAL_DIR": root, "PLAT_PER_KEYS_FILE": secrets.keyFile, "PLAT_PER_MAINT_EXECUTE": "1"}}
}

// cliResumeG2 覆盖 G2 旧密文损坏导致批次中断后修复续做。
func cliResumeG2(t *testing.T, runner cliRunner, s cliResumeG2State) {
	t.Helper()
	// 第二件损坏使第一批中途失败，但第一件已提交。
	if res := runner.run(t, cliInvocation{command: "per-key-reseal", input: s.reseal, password: s.f.preparerPwd, env: s.env}); res.err == nil || countItemVersion(t, s.f, "PHONE", 1) != 1 {
		t.Fatalf("G2 中断未保留第一件进度：%v %s", res.err, res.stderr)
	}
	s.f.db.Client.HcmPerSecret.UpdateOneID(s.itemID).SetCipher(s.saved).ExecX(s.f.ctx)
	if res := runner.run(t, cliInvocation{command: "per-key-reseal", input: s.reseal, password: s.f.preparerPwd, env: s.env}); res.err != nil || countItemVersion(t, s.f, "PHONE", 1) != 0 {
		t.Fatalf("G2 重跑未接着完成：%v %s", res.err, res.stderr)
	}
}

// cliScenarioResume 依次覆盖 G1 和 G2 的中断重入。
func cliScenarioResume(t *testing.T, runner cliRunner) {
	t.Run("G1", func(t *testing.T) {
		f := newCLIFixture(t, runner.dsn)
		cliResumeG1(t, runner, newCLIResumeG1(t, runner, f))
	})
	t.Run("G2", func(t *testing.T) {
		f := newCLIFixture(t, runner.dsn)
		cliResumeG2(t, runner, newCLIResumeG2(t, f))
	})
}

// cliScenarioTampered 改签章清单字段必须在线拒绝且零写入。
func cliScenarioTampered(t *testing.T, runner cliRunner) {
	f := newCLIFixture(t, runner.dsn)
	fence := f.fence(t)
	root := t.TempDir()
	piece, key := f.seedFilePiece(t, fileSeed{root: root, rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-cli-tamper")})
	vault := writeMaintVault(t, maintVaultRows([2]any{"ID", int32(1)}))
	items := f.signItems(t, fence, piece)
	items[0].Conversion.Piece.Subject = "P999"
	env := map[string]string{"PLAT_PER_MATERIAL_DIR": root, "PLAT_PER_KEYS_FILE": vault, "PLAT_PER_SIGN_KEY": f.signKey, "PLAT_PER_MAINT_EXECUTE": "1"}
	res := runner.run(t, cliInvocation{command: "per-conversion-transfer", password: f.preparerPwd, env: env,
		input: conversionTransferInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-tamper", Items: items}})
	// 篡改后既不落映射也不能删除原附件。
	if res.err == nil || countTable(t, f, "hcm_per_archive_map") != 0 || !fileExists(filepath.Join(root, key)) {
		t.Fatalf("篡改清单未被拒绝或发生写入：%v %s", res.err, res.stderr)
	}
}

// cliReconcileState 保存核账不符场景的密钥、任务和退役输入。
type cliReconcileState struct {
	f      *maintFixture     // 隔离夹具。
	retire keyRetireInput    // 退役输入。
	env    map[string]string // 执行环境。
}

// newCLIReconcile 建立核账不符场景的密钥和任务现场。
func newCLIReconcile(t *testing.T, runner cliRunner) cliReconcileState {
	t.Helper()
	f := newCLIFixture(t, runner.dsn)
	secrets := f.seedOldSecrets(t, "ID", 2)
	f.seedRetireTask(t, "ID", 1, f.preparerID)
	env := map[string]string{"PLAT_PER_MATERIAL_DIR": t.TempDir(), "PLAT_PER_KEYS_FILE": secrets.keyFile, "PLAT_PER_MAINT_EXECUTE": "1"}
	retire := keyRetireInput{Username: f.checker.Username, BookID: f.bookID, RequestKey: "cli-reconcile", TenantID: f.tenantID,
		Item: "ID", OldVersion: 1, Backup: backupInput{Verified: true, TenantID: f.tenantID, Item: "ID", OldVersion: 1, EvidenceRef: "backup-cli"}}
	return cliReconcileState{f: f, retire: retire, env: env}
}

// cliScenarioReconcile 库内存量或备份核对不符都拒绝退役。
func cliScenarioReconcile(t *testing.T, runner cliRunner) {
	state := newCLIReconcile(t, runner)
	f, retire, env := state.f, state.retire, state.env
	// 未重封前库内仍有旧版，即使备份确认完整也必须拒绝。
	if res := runner.run(t, cliInvocation{command: "per-key-retire", input: retire, password: f.checkerPwd, env: env}); res.err == nil || countEvents(t, f, "PER_RETIRE") != 0 {
		t.Fatalf("库内旧版未清仍退役：%v %s", res.err, res.stderr)
	}
	reseal := keyResealInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-reconcile-reseal",
		TenantID: f.tenantID, Item: "ID", OldVersion: 1, BatchSize: 10}
	if res := runner.run(t, cliInvocation{command: "per-key-reseal", input: reseal, password: f.preparerPwd, env: env}); res.err != nil || countRowsVersion(t, f, 1) != 0 {
		t.Fatalf("重封失败：%v %s", res.err, res.stderr)
	}
	// 核账确认不完整时仍不得退旧钥。
	retire.Backup.Verified = false
	if res := runner.run(t, cliInvocation{command: "per-key-retire", input: retire, password: f.checkerPwd, env: env}); res.err == nil || countEvents(t, f, "PER_RETIRE") != 0 {
		t.Fatalf("核账不符仍退役：%v %s", res.err, res.stderr)
	}
}

// cliScenarioSelfCheck 准备人即使核对通过也不能自己退役同一旧钥。
func cliScenarioSelfCheck(t *testing.T, runner cliRunner) {
	f := newCLIFixture(t, runner.dsn)
	secrets := f.seedOldSecrets(t, "ID", 1)
	jobID := f.seedRetireTask(t, "ID", 1, f.preparerID)
	env := map[string]string{"PLAT_PER_MATERIAL_DIR": t.TempDir(), "PLAT_PER_KEYS_FILE": secrets.keyFile, "PLAT_PER_MAINT_EXECUTE": "1"}
	reseal := keyResealInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-self-reseal",
		TenantID: f.tenantID, Item: "ID", OldVersion: 1, BatchSize: 10}
	if res := runner.run(t, cliInvocation{command: "per-key-reseal", input: reseal, password: f.preparerPwd, env: env}); res.err != nil {
		t.Fatalf("准备人重封失败：%v %s", res.err, res.stderr)
	}
	retire := keyRetireInput{Username: f.preparer.Username, BookID: f.bookID, RequestKey: "cli-self-retire", TenantID: f.tenantID,
		Item: "ID", OldVersion: 1, Backup: backupInput{Verified: true, TenantID: f.tenantID, Item: "ID", OldVersion: 1, EvidenceRef: "backup-cli"}}
	// 准备人与核对人同一自然人时必须在退役前拒绝。
	if res := runner.run(t, cliInvocation{command: "per-key-retire", input: retire, password: f.preparerPwd, env: env}); res.err == nil || countEvents(t, f, "PER_RETIRE") != 0 {
		t.Fatalf("同一人自核仍退役：%v %s", res.err, res.stderr)
	}
	if !taskReady(t, f, jobID) {
		t.Fatal("自核拒绝改写了原任务")
	}
}

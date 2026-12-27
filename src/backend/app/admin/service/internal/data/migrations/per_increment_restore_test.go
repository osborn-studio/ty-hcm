// 仅归档本测试生成的随机模式。恢复必须同时通过原账、目录和新许可核对。
package migrations

import (
	"bytes"
	"database/sql"
	"os"
	"os/exec"
	"regexp"
	"testing"
)

// restoreEnv 固定回环专库、端口及随机模式，禁止把连接凭据作为命令行参数。
func restoreEnv(t *testing.T, db *sql.DB, name string) []string {
	t.Helper()
	target := fenceTarget(t)
	fenceVerifyServer(t, db, target)
	// 只接受本文件临时建库入口产生的模式名。
	if !regexp.MustCompile(`^hcm_test_[0-9]+$`).MatchString(name) {
		t.Fatal("归档目标越过临时模式")
	}
	password, _ := target.User.Password()
	return []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "PATH=" + os.Getenv("PATH"),
		"TEMP=" + os.Getenv("TEMP"), "TMP=" + os.Getenv("TMP"), "PGDATABASE=plat_test",
		"PGHOST=" + target.Hostname(), "PGPORT=" + target.Port(), "PGSSLMODE=disable",
		"PGUSER=" + target.User.Username(), "PGPASSWORD=" + password}
}

// restoreSchema 只把当前模式的归档经内存交给恢复程序，失败不回显原件或连接信息。
func restoreSchema(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	env := restoreEnv(t, db, name)
	dump := exec.CommandContext(t.Context(), "pg_dump", "-w", "-Fc", "--no-owner", "--no-privileges", "--strict-names", "--schema", name)
	dump.Env = env
	body, err := dump.Output()
	defer clear(body)
	checkOK(t, err)
	// 归档只含本测试模式，以单事务清理、重建原对象。
	restore := exec.CommandContext(t.Context(), "pg_restore", "-w", "--dbname=plat_test", "--no-owner", "--no-privileges",
		"--single-transaction", "--clean", "--if-exists")
	restore.Env = env
	restore.Stdin = bytes.NewReader(body)
	checkOK(t, restore.Run())
}

// TestPERIncrementRestore 分别恢复第一批和本次增量备份，原许可仍须精确匹配重建后的模式。
func TestPERIncrementRestore(t *testing.T) {
	db := priorProtection(t)
	for _, fp := range []string{per0011TrustedFingerprint, PERGuardFingerprint()} {
		p := signGuard9(t, db)
		requirePER0003SameFingerprint(t, fp, p.Created)
		original := seatExclusions(t, db)
		restoreSchema(t, db, p.Schema)
		if original == seatExclusions(t, db) || len(PERDrift(p.Before, captureTrial8(t, db))) != 0 {
			t.Fatal("未真正恢复或原账已漂移")
		}
		// 检查恢复态后交给受控入口，不对归档做修补。
		requirePER0003SameFingerprint(t, fp, guardFingerprint9(t, db))
		checkOK(t, PreparePER(t.Context(), db, p, func() error { return errPERGate }))
		requireStoredBodies9(t, db, PERGuardFingerprint())
		secretIndexID(t, db)
	}
}

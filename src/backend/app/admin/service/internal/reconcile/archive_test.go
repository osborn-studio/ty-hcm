// 物理演练只编译到测试程序。只接受本测试产生的随机模式和内存归档。
package reconcile

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"testing"

	"go-wind-admin/app/admin/service/internal/directory"
)

// errDrift 是没有业务覆盖许可的明确阻断状态。
var errDrift = errors.New("冻结后存在未核增量，拒绝还原")

// archive 的内容不落库、不输出到日志，进程结束前清理。
type archive struct {
	before Snapshot // 冻结时业务数据摘要
	body   []byte   // 仅含当前临时模式的 PostgreSQL 自定义格式归档
	digest [32]byte // 归档校验值
}

// environment 仅复用 localdb.OpenTest 已批准的专用连接。拒绝用户追加连接选项。
func environment(t *testing.T, name string) []string {
	t.Helper()
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || !testName.MatchString(name) {
		t.Fatal("回退目标不在隔离范围内")
	}
	password, _ := u.User.Password()
	// 不把账号、口令或连接串放入进程参数。
	return []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "PATH=" + os.Getenv("PATH"),
		"TEMP=" + os.Getenv("TEMP"), "TMP=" + os.Getenv("TMP"), "PGDATABASE=plat_test", "PGHOST=" + u.Hostname(),
		"PGUSER=" + u.User.Username(), "PGPASSWORD=" + password, "PGPORT=" + u.Port(), "PGSSLMODE=disable", "PGOPTIONS=-csearch_path=" + name}
}

// pg 全程禁止终端交互，数据库凭据仅在当前子进程环境中传递。
func (f *fixture) pg(t *testing.T, input []byte, program string, args ...string) []byte {
	t.Helper()
	name, err := scope(f.ctx, f.db.Client)
	check(t, err)
	cmd := exec.CommandContext(f.ctx, program, args...)
	cmd.Env = environment(t, name)
	cmd.Stdin = bytes.NewReader(input)
	body, err := cmd.Output()
	// 只显示退出码，不输出归档、数据库连接或失败行。
	if err != nil {
		t.Fatalf("%s 隔离演练失败 %v", program, err)
	}
	return body
}

// legacy 模拟缺少目录回查索引的旧结构。搜索路径仅含本次临时模式。
func (f *fixture) legacy(t *testing.T) {
	f.indexState(t, true)
	f.pg(t, nil, "psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", "DROP INDEX directorychange_tenant_id_resource_object_id_id")
	f.indexState(t, false)
}

// indexState 直接检查数据库索引，排除只比较内存元数据的假成功。
func (f *fixture) indexState(t *testing.T, want bool) {
	data := f.pg(t, nil, "psql", "-X", "-w", "-A", "-t", "-c",
		"SELECT to_regclass('directorychange_tenant_id_resource_object_id_id') IS NOT NULL")
	expected := "f"
	if want {
		expected = "t"
	}
	if string(bytes.TrimSpace(data)) != expected {
		t.Fatalf("目录回查索引应存在=%v", want)
	}
}

// upgrade 走真实 Ent 和补充约束迁移，重复目录种子不得增加权限。
func (f *fixture) upgrade(t *testing.T) {
	check(t, f.db.Prepare(f.ctx))
	check(t, directory.SeedPermissions(f.ctx, f.db.Client))
	f.indexState(t, true)
}

// capture 对照数据库实际状态。读取失败中止操作。
func (f *fixture) capture(t *testing.T) Snapshot {
	t.Helper()
	s, err := Capture(f.ctx, f.db.Client)
	check(t, err)
	return s
}

// backup 对唯一测试进程拥有的模式冻结前后两次核对，归档中禁止含其他模式。
func (f *fixture) backup(t *testing.T) archive {
	s := f.capture(t)
	data := f.pg(t, nil, "pg_dump", "-w", "-Fc", "--no-owner", "--no-privileges", "--schema", s.schema, "--strict-names")
	t.Cleanup(func() { clear(data) })
	// 归档须为有效自定义格式且冻结期间没有新写入。
	if !bytes.HasPrefix(data, []byte("PGDMP")) || !Compare(s, f.capture(t)).CanRestore() {
		t.Fatal("归档期间出现差异")
	}
	t.Logf("已冻结 %d 条，归档 %d 字节，未决 %v", len(s.rows), len(data), s.pending)
	return archive{s, data, sha256.Sum256(data)}
}

// restore 仅恢复当前进程自己导出的字节，禁止加载外部归档。任何增量直接拒绝。
func (f *fixture) restore(t *testing.T, b archive) error {
	if sha256.Sum256(b.body) != b.digest || !Compare(b.before, f.capture(t)).CanRestore() {
		return errDrift
	}
	// 本次测试模式不对外提供业务服务。事务化清理和恢复仅涉及本次归档内的对象。
	f.pg(t, b.body, "pg_restore", "-w", "--dbname=plat_test", "--schema", b.before.schema, "--single-transaction", "--clean", "--if-exists", "--no-owner", "--no-privileges")
	if !Compare(b.before, f.capture(t)).CanRestore() {
		return errors.New("恢复后记录不一致")
	}
	return nil
}

// 真实备份和恢复后的再次清除。先备份、再清除、再恢复，全程使用正式命令。
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/purgelog"
	"go-wind-admin/app/admin/service/internal/service"
)

// pgTool 只连本机测试库，口令经环境变量传递，不出现在参数里。
func pgTool(t *testing.T, tool string, args ...string) *exec.Cmd {
	t.Helper()
	path, err := exec.LookPath(tool)
	if err != nil {
		t.Skip("需要 PostgreSQL 客户端")
	}
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", u.Hostname())
	require.Equal(t, "/plat_test", u.Path)
	// 子进程不继承其他数据库参数。
	secret, _ := u.User.Password()
	cmd := exec.CommandContext(t.Context(), path, args...)
	cmd.Env = []string{"PGHOST=127.0.0.1", "PGPORT=" + u.Port(), "PGUSER=" + u.User.Username(), "PGPASSWORD=" + secret,
		"PGDATABASE=plat_test", "PGSSLMODE=disable", "PGCONNECT_TIMEOUT=5", "PGPASSFILE=/dev/null"}
	return cmd
}

// schema 本例的随机模式名。
func (c *purgeCase) schema(t *testing.T) string {
	t.Helper()
	name, err := c.db.Client.HcmBook.Query().Aggregate(func(*entsql.Selector) string { return "current_schema()" }).String(c.ctx)
	require.NoError(t, err)
	require.Regexp(t, `^plat_[a-z0-9]+$`, name)
	return name
}

// backup 只备份本例的随机模式。
func (c *purgeCase) backup(t *testing.T) []byte {
	t.Helper()
	out, err := pgTool(t, "pg_dump", "-w", "-Fc", "--no-owner", "--no-privileges", "--strict-names", "--schema", c.schema(t)).Output()
	require.NoError(t, err)
	require.NotEmpty(t, out)
	return out
}

// restore 清空本例模式后恢复旧备份。
func (c *purgeCase) restore(t *testing.T, body []byte) {
	t.Helper()
	name := c.schema(t)
	drop := "DROP SCHEMA " + name + " CASCADE; CREATE SCHEMA " + name
	require.NoError(t, pgTool(t, "psql", "-w", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-c", drop).Run())
	cmd := pgTool(t, "pg_restore", "-w", "--dbname=plat_test", "--no-owner", "--no-privileges", "--single-transaction", "--schema", name)
	cmd.Stdin = bytes.NewReader(body)
	require.NoError(t, cmd.Run())
}

// signer 合成的离线签名人。
type signer struct {
	key   string // 私钥文件
	draft string // 待签清单
	file  string // 已签清单
}

// newSigner 生成仅用于本例的密钥，私钥按标准格式保存。
func newSigner(t *testing.T) signer {
	t.Helper()
	pub, priv := recleanTestKey(t)
	raw, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	dir := t.TempDir()
	s := signer{key: filepath.Join(dir, "sign.pem"), draft: filepath.Join(dir, "draft.json"), file: filepath.Join(dir, "signed.json")}
	require.NoError(t, os.WriteFile(s.key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}), 0600))
	t.Setenv("PLAT_PER_SIGN_KEY", base64.StdEncoding.EncodeToString(pub))
	t.Setenv("PLAT_PER_RECOVERY_DRAFT", s.draft)
	t.Setenv("PLAT_PER_RECOVERY_FILE", s.file)
	return s
}

// env 离线机器只有签名所需的三个路径，没有数据库配置。
func (s signer) env(name string) string {
	return map[string]string{"PLAT_PER_RECOVERY_DRAFT": s.draft, "PLAT_PER_RECOVERY_FILE": s.file, "PLAT_PER_SIGN_PRIVATE_FILE": s.key}[name]
}

// restored 备份、清除、恢复旧备份，留下一个需要再次清除的旧库。
func restored(t *testing.T) *purgeCase {
	t.Helper()
	c := newPurgeCase(t)
	c.enable(t)
	old := c.backup(t)
	c.runOnce(t, 1)
	require.True(t, c.purged())
	c.restore(t, old)
	// 已清除的资料确实跟着旧备份回来了。
	c.requireUntouched(t)
	t.Setenv("PLAT_PER_RECOVERY_ISOLATED", "1")
	return c
}

// TestPurgeRestoreBackup 旧备份恢复后，已清除的重新清掉，仍有效的一个字节都不变。
func TestPurgeRestoreBackup(t *testing.T) {
	c := restored(t)
	s := newSigner(t)
	kept := c.row(c.kept)
	require.NotEmpty(t, *kept.Cipher)
	// 旧库不能直接启动，日常任务也不会自行处理。
	require.ErrorIs(t, guardPurgeLedger(t.Context(), c.db.Client), errPurgeStale)
	require.Error(t, c.command(t, "per-purge-check"))
	require.NoError(t, c.command(t, "per-purge-export"))
	require.NoError(t, signReclean(s.env))
	require.NoError(t, recoverPersonnelPurge(t.Context(), c.db))
	require.True(t, c.purged())
	again := c.row(c.kept)
	require.Equal(t, kept.Cipher, again.Cipher)
	require.Equal(t, kept.Version, again.Version)
	require.Equal(t, "OPEN", again.EraseState)
	// 同一份清单重复执行不再改动任何资料。
	require.NoError(t, recoverPersonnelPurge(t.Context(), c.db))
	require.Equal(t, kept.Cipher, c.row(c.kept).Cipher)
	// 收尾后可以正常核对和启动，日常任务继续工作且不碰有效资料。
	require.NoError(t, c.command(t, "per-purge-check"))
	require.NoError(t, guardPurgeLedger(t.Context(), c.db.Client))
	c.runOnce(t, 0)
	require.Equal(t, kept.Cipher, c.row(c.kept).Cipher)
}

// runOnce 直接执行一轮正式清除并核对件数。单线执行，不留下第二个数据库会话。
func (c *purgeCase) runOnce(t *testing.T, want int) {
	t.Helper()
	keys := data.InstalledPersonnelKeys()
	deps, _ := purgeDeps(keys)
	deps.At = time.Now()
	n, err := service.RunDuePurgesWith(c.ctx, c.db.Client, keys, deps)
	require.NoError(t, err)
	require.Equal(t, want, n)
}

// TestPurgeRestoreBeforeFirst 备份早于首次启用时，库内没有登记，也能再次清除并补回登记。
func TestPurgeRestoreBeforeFirst(t *testing.T) {
	c := newPurgeCase(t)
	old := c.backup(t)
	c.enable(t)
	c.runOnce(t, 1)
	c.restore(t, old)
	c.requireUntouched(t)
	s := newSigner(t)
	t.Setenv("PLAT_PER_RECOVERY_ISOLATED", "1")
	// 重新声明首次启用也不能绕过。
	t.Setenv("PLAT_PER_PURGE_JOURNAL_FIRST", "1")
	require.Error(t, c.command(t, "per-purge-init"))
	require.ErrorIs(t, guardPurgeLedger(t.Context(), c.db.Client), errPurgeStale)
	require.NoError(t, c.command(t, "per-purge-export"))
	require.NoError(t, signReclean(s.env))
	require.NoError(t, recoverPersonnelPurge(t.Context(), c.db))
	require.True(t, c.purged())
	require.NoError(t, c.command(t, "per-purge-check"))
}

// signedCase 旧库已恢复，清单已导出并签名。
func signedCase(t *testing.T) (*purgeCase, signer) {
	t.Helper()
	c := restored(t)
	s := newSigner(t)
	require.NoError(t, c.command(t, "per-purge-export"))
	require.NoError(t, signReclean(s.env))
	return c, s
}

// requireRejected 命令拒绝，且两份资料都没有变化。
func (c *purgeCase) requireRejected(t *testing.T) {
	t.Helper()
	require.Error(t, recoverPersonnelPurge(t.Context(), c.db))
	c.requireUntouched(t)
}

// TestPurgeRestoreRejects 换公钥、没有签名、没有隔离和缺目录都拒绝，库里不动。
func TestPurgeRestoreRejects(t *testing.T) {
	c, s := signedCase(t)
	pub, _ := recleanTestKey(t)
	for name, env := range map[string][2]string{
		"没有签名":   {"PLAT_PER_RECOVERY_FILE", s.draft},
		"换公钥":    {"PLAT_PER_SIGN_KEY", base64.StdEncoding.EncodeToString(pub)},
		"没有声明隔离": {"PLAT_PER_RECOVERY_ISOLATED", ""},
		"没有记录目录": {"PLAT_PER_PURGE_JOURNAL_DIR", ""},
		"写入已关闭":  {"PLAT_BOOKS", "0"},
	} {
		// 每次只改一项，其余保持可以通过的状态。
		t.Run(name, func(t *testing.T) {
			t.Setenv(env[0], env[1])
			c.requireRejected(t)
		})
	}
	// 缺目录时给出明确原因。
	t.Setenv("PLAT_PER_PURGE_JOURNAL_DIR", "")
	require.ErrorIs(t, recoverPersonnelPurge(t.Context(), c.db), errRecleanUnconfigured)
}

// TestPurgeRestoreTampered 把清单里的编号换成仍有效的资料，签名失效，有效资料不会被误删。
func TestPurgeRestoreTampered(t *testing.T) {
	c, s := signedCase(t)
	good, err := os.ReadFile(s.file)
	require.NoError(t, err)
	var b recleanBundle
	require.NoError(t, json.Unmarshal(good, &b))
	b.Lists[0].Proofs[0].ID = c.kept
	raw, err := json.Marshal(b)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(s.file, raw, 0600))
	c.requireRejected(t)
}

// TestPurgeRestoreMisled 签名人误签了仍有效的资料，记录里没有它的清除事件，同样拒绝。
func TestPurgeRestoreMisled(t *testing.T) {
	c, s := signedCase(t)
	require.NoError(t, os.Remove(s.file))
	draft, err := os.ReadFile(s.draft)
	require.NoError(t, err)
	var b recleanBundle
	require.NoError(t, json.Unmarshal(draft, &b))
	row, p := c.row(c.kept), &b.Lists[0].Proofs[0]
	p.ID, p.UID, p.Item = row.ID, row.UID, row.Item
	raw, err := json.Marshal(b)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(s.draft, raw, 0600))
	// 签名本身有效，仍要和记录逐件核对。
	require.NoError(t, signReclean(s.env))
	c.requireRejected(t)
}

// TestPurgeRestoreMoved 签名之后记录又有新内容，清单就不是最新的。
func TestPurgeRestoreMoved(t *testing.T) {
	c, _ := signedCase(t)
	c.advance(t)
	c.requireRejected(t)
}

// advance 在记录里追加一件已清除的其他资料。
func (c *purgeCase) advance(t *testing.T) {
	t.Helper()
	store, err := purgelog.Open(c.dir)
	require.NoError(t, err)
	l, err := store.Lock(c.ctx, 1)
	require.NoError(t, err)
	e := purgelog.Event{ID: 999, UID: rand.Text(), Item: "ASSET", Epoch: 1, Version: 3, Stage: "PURGED", Part: 1, Total: 1, Through: l.Water() + 1}
	require.NoError(t, l.Append(e))
	require.NoError(t, l.Keep())
	require.NoError(t, l.Close())
}

// TestPurgeRestoreGuard 没有再次清除前，正式启动入口直接拒绝。
func TestPurgeRestoreGuard(t *testing.T) {
	c := restored(t)
	t.Setenv("VITE_AES_KEY", "0123456789abcdef")
	require.ErrorIs(t, serve(c.db), errPurgeStale)
	c.requireUntouched(t)
}

// TestPurgeExportRefuses 导出同样要求隔离声明，且不覆盖已有文件。
func TestPurgeExportRefuses(t *testing.T) {
	c := restored(t)
	s := newSigner(t)
	t.Setenv("PLAT_PER_RECOVERY_ISOLATED", "")
	require.Error(t, c.command(t, "per-purge-export"))
	require.NoFileExists(t, s.draft)
	t.Setenv("PLAT_PER_RECOVERY_ISOLATED", "1")
	require.NoError(t, c.command(t, "per-purge-export"))
	info, err := os.Stat(s.draft)
	require.NoError(t, err)
	require.EqualValues(t, 0600, info.Mode().Perm())
	require.Error(t, c.command(t, "per-purge-export"))
	// 清单只有编号和版本。
	body, err := os.ReadFile(s.draft)
	require.NoError(t, err)
	require.NotContains(t, string(body), "合成甲")
	require.NotContains(t, string(body), "subject")
}

// sampleList 合成的一家企业清单，空列表与读回后的形态一致。
func sampleList() recleanList {
	proof := recleanProofSample()
	proof.Prior = []recleanUse{}
	return recleanList{Tenant: 1, Water: 9, No: 12, Sum: purgeDigest("tail"), Proofs: []recleanProof{proof}}
}

// writeDraft 写入待签清单。
func (s signer) writeDraft(t *testing.T, list recleanList) {
	t.Helper()
	raw, err := json.Marshal(recleanBundle{Lists: []recleanList{list}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(s.draft, raw, 0600))
}

// TestPurgeSignOffline 签过的清单能用公钥验读，已有的文件不覆盖。
func TestPurgeSignOffline(t *testing.T) {
	s := newSigner(t)
	s.writeDraft(t, sampleList())
	require.NoError(t, signReclean(s.env))
	require.Error(t, signReclean(s.env))
	pub, err := recleanSignKey(os.Getenv)
	require.NoError(t, err)
	b, err := readRecleanBundle(s.file, pub)
	require.NoError(t, err)
	require.Equal(t, []recleanList{sampleList()}, b.Lists)
}

// TestPurgeSignRefuses 有数据库配置的机器不能签名，私钥权限过宽也拒绝。
func TestPurgeSignRefuses(t *testing.T) {
	s := newSigner(t)
	s.writeDraft(t, sampleList())
	online := func(name string) string {
		if name == "PLAT_DSN" {
			return "configured"
		}
		return s.env(name)
	}
	require.ErrorIs(t, signReclean(online), errSignOnline)
	// 私钥权限过宽时不读取。
	require.NoError(t, os.Chmod(s.key, 0644))
	require.ErrorIs(t, signReclean(s.env), errSignKey)
	require.NoFileExists(t, s.file)
}

// TestPurgeSignCommand 签名命令不连接数据库，没有连接串也能进入签名步骤。
func TestPurgeSignCommand(t *testing.T) {
	s := newSigner(t)
	t.Setenv("PLAT_DSN", "")
	t.Setenv("PLAT_DB_TARGET", "")
	t.Setenv("PLAT_PER_SIGN_PRIVATE_FILE", s.key)
	s.writeDraft(t, sampleList())
	require.NoError(t, run(context.Background(), []string{"per-purge-sign"}))
	require.FileExists(t, s.file)
}

// TestPurgeBundleSingle 原来的单件清单仍可验读，换成多件格式后逐件相同。
func TestPurgeBundleSingle(t *testing.T) {
	pub, priv := recleanTestKey(t)
	path := filepath.Join(t.TempDir(), "single.json")
	writeRecleanFile(t, path, recleanProofSample(), priv)
	b, err := readRecleanBundle(path, pub)
	require.NoError(t, err)
	require.Len(t, b.Lists, 1)
	want := recleanProofSample()
	want.Prior = []recleanUse{}
	require.Equal(t, want, b.Lists[0].Proofs[0])
	_, err = readRecleanBundle(path, ed25519.PublicKey(make([]byte, 31)))
	require.Error(t, err)
}

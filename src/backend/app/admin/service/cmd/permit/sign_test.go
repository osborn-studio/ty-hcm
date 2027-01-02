// 签发只用本例临时生成的密钥和虚构清单，不连接数据库。
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	// 私钥按 openssl 生成的格式保存。
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// 许可的对错一律由正式校验判断。
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// signing 是一次签发要用的全部材料，文件都写在本例的临时目录。
type signing struct {
	inventory any                // 部署机交来的清单，可以换成不合规的内容
	rehearsal any                // 演练结果
	private   ed25519.PrivateKey // 本例临时生成的私钥
	keyFile   string             // 私钥文件
	answer    string             // 签发人输入的确认
	more      []string           // 附加参数
}

// syntheticDigest 虚构的结构指纹，只要求格式正确。
func syntheticDigest(mark string) string { return strings.Repeat(mark, 64) }

// newSigning 准备一次能签成的第一步，各用例只改动要验证的一项。
func newSigning(t *testing.T) *signing {
	t.Helper()
	path, private := newKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	guard := migrations.PERGuardFingerprint()
	// 两份记录来自同一版程序，数据库小版本可以不同。
	return &signing{
		inventory: manifest{Kind: kindInventory, Database: "hrm_trial", Schema: "hrm", Installer: "hrm_app", Mark: "trial",
			Server: 170012, Retired: []string{"hrm_retired"}, Stage: "EMPTY", Fingerprint: syntheticDigest("a"), Target: guard, TakenAt: now},
		rehearsal: rehearsal{Kind: kindRehearsal, Server: 170010, Empty: syntheticDigest("a"), Created: syntheticDigest("b"),
			Installed: syntheticDigest("c"), Guarded: guard, TakenAt: now},
		private: private, keyFile: path, answer: "确认签发 hrm_trial 0010\n",
	}
}

// newKey 临时生成一把私钥，写成权限 600 的文件。
func newKey(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "sign.pem")
	writeKey(t, path, private)
	return path, private
}

// writeKey 按 openssl 的格式保存任意一种私钥。
func writeKey(t *testing.T, path string, key any) {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600))
}

// writeRecord 把一份记录写进临时文件，字符串按原文写。
func writeRecord(t *testing.T, value any) string {
	t.Helper()
	data, ok := value.(string)
	if !ok {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		data = string(raw)
	}
	path := filepath.Join(t.TempDir(), "record.json")
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
	return path
}

// run 执行签发命令，返回许可、给人看的说明和错误。碰到数据库就直接失败。
func (s *signing) run(t *testing.T) (string, string, error) {
	t.Helper()
	var out, tip bytes.Buffer
	refuse := func(context.Context, string) (*localdb.Database, error) {
		t.Fatal("签发不能连接数据库")
		return nil, nil
	}
	c := command{in: strings.NewReader(s.answer), out: &out, tip: &tip, env: os.Getenv, open: refuse, isolated: refuse}
	args := []string{"sign", "-inventory", writeRecord(t, s.inventory), "-rehearsal", writeRecord(t, s.rehearsal), "-key", s.keyFile}
	err := c.run(t.Context(), append(args, s.more...))
	return strings.TrimSpace(out.String()), tip.String(), err
}

// public 返回部署机要配置的公钥文本。
func (s *signing) public() string {
	return base64.StdEncoding.EncodeToString(s.private.Public().(ed25519.PublicKey))
}

// requireRefused 拒绝时没有许可，说明和报错里都搜不到私钥。
func (s *signing) requireRefused(t *testing.T, note string) {
	t.Helper()
	out, tip, err := s.run(t)
	require.Error(t, err, note)
	require.Empty(t, out, note)
	requireClean(t, tip+err.Error(), privateForms(s.private)...)
}

// privateForms 列出私钥可能被打印成的各种样子。
func privateForms(key ed25519.PrivateKey) []string {
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	enc := base64.StdEncoding.EncodeToString
	return []string{enc(key), enc(key.Seed()), enc(der), hex.EncodeToString(key.Seed()), string(key.Seed()), "PRIVATE KEY"}
}

// requireClean 失败时不打印原文，避免把要找的内容写进测试日志。
func requireClean(t *testing.T, text string, secrets ...string) {
	t.Helper()
	for i, secret := range secrets {
		require.False(t, secret != "" && strings.Contains(text, secret), "输出里出现了第 %d 项敏感内容", i)
	}
}

// TestPermitAccepted 签出的许可能被正式校验接受，内容只来自清单和演练。
func TestPermitAccepted(t *testing.T) {
	s := newSigning(t)
	out, tip, err := s.run(t)
	require.NoError(t, err)
	requireClean(t, out+tip, privateForms(s.private)...)
	p, err := migrations.ReadPERPermit(out, s.public())
	require.NoError(t, err)
	// 安装身份、停用账号和版本都要落进签名范围。
	require.Equal(t, [2]string{"hrm_trial", "hrm"}, [2]string{p.Database, p.Schema})
	require.Equal(t, migrations.PERFence{Installer: "hrm_app", Retired: []string{"hrm_retired"}, Version: "0010", Frozen: true}, p.Fence)
	empty := migrations.PERInventory{Stage: "EMPTY", Fingerprint: syntheticDigest("a")}
	require.Equal(t, [2]migrations.PERInventory{empty, empty}, [2]migrations.PERInventory{p.Before, p.Restored})
	require.Equal(t, [2]string{syntheticDigest("b"), syntheticDigest("c")}, [2]string{p.Created, p.Installed})
	require.InDelta(t, time.Now().Add(30*time.Minute).Unix(), p.Expires, 30)
}

// TestPermitTampered 许可的每一个字节都受签名保护，换公钥也不能通过。
func TestPermitTampered(t *testing.T) {
	s := newSigning(t)
	out, _, err := s.run(t)
	require.NoError(t, err)
	require.NotEmpty(t, out)
	for i := range out {
		bad := []byte(out)
		// 换成另一个合法字符，避免只测到编码错误。
		bad[i] = 'A'
		if out[i] == 'A' {
			bad[i] = 'B'
		}
		_, err = migrations.ReadPERPermit(string(bad), s.public())
		require.Error(t, err, i)
	}
	_, err = migrations.ReadPERPermit(out, newSigning(t).public())
	require.Error(t, err)
}

// TestPermitExpired 过期的许可签不出来，即使签名正确，校验也拒绝。
func TestPermitExpired(t *testing.T) {
	s := newSigning(t)
	m, r := s.inventory.(manifest), s.rehearsal.(rehearsal)
	p, err := plan(m, r, time.Now().Add(-time.Second))
	require.NoError(t, err)
	_, err = sign(p, s.private)
	require.ErrorIs(t, err, errLifetime)
	// 绕开签发检查直接签名，正式校验仍然拒绝。
	raw, err := encode(p, s.private)
	require.NoError(t, err)
	_, err = migrations.ReadPERPermit(raw, s.public())
	require.Error(t, err)
}

// TestPermitLifetime 有效期只接受 1 到 60 分钟，签名函数自己也要核对。
func TestPermitLifetime(t *testing.T) {
	for _, minutes := range []string{"0", "-1", "61", "1440", "30m", ""} {
		s := newSigning(t)
		s.more = []string{"-minutes", minutes}
		s.requireRefused(t, minutes)
	}
	s := newSigning(t)
	s.more = []string{"-minutes", "60"}
	out, _, err := s.run(t)
	require.NoError(t, err)
	p, err := migrations.ReadPERPermit(out, s.public())
	require.NoError(t, err)
	// 跳过命令参数，直接给出更长的时间也不行。
	p.Expires = time.Now().Add(time.Hour + time.Minute).Unix()
	_, err = sign(p, s.private)
	require.ErrorIs(t, err, errLifetime)
}

// TestPermitConfirm 先列清楚再签，没有逐字确认就没有许可。
func TestPermitConfirm(t *testing.T) {
	for _, answer := range []string{"", "\n", "y\n", "确认签发\n", "确认签发 hrm_trial 0011\n", "确认签发 hrm_other 0010\n"} {
		s := newSigning(t)
		s.answer = answer
		out, tip, err := s.run(t)
		require.ErrorIs(t, err, errConfirm, answer)
		require.Empty(t, out)
		// 拒绝前也必须已经列出全部内容。
		for _, text := range []string{"hrm_trial", "hrm_app", "hrm_retired", "trial", "空 → 0010", "17.12", "17.10", "30 分钟",
			syntheticDigest("a"), syntheticDigest("b"), syntheticDigest("c"), s.public(), "确认签发 hrm_trial 0010"} {
			require.Contains(t, tip, text)
		}
	}
}

// TestPermitSecondStep 第二步只做保护切换，恢复结果取自演练，不照抄清单。
func TestPermitSecondStep(t *testing.T) {
	s := newSigning(t)
	m, r := s.inventory.(manifest), s.rehearsal.(rehearsal)
	m.Stage, m.Fingerprint = "0010", r.Installed
	p, err := plan(m, r, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, "0011", p.Fence.Version)
	before := migrations.PERInventory{Stage: "0010", Fingerprint: r.Installed}
	require.Equal(t, [2]migrations.PERInventory{before, before}, [2]migrations.PERInventory{p.Before, p.Restored})
	// 这一步不建表，起点就是当前结构，终点是登记的保护结构。
	require.Equal(t, [2]string{r.Installed, r.Guarded}, [2]string{p.Created, p.Installed})
	m.Fingerprint = syntheticDigest("d")
	_, err = plan(m, r, time.Now().Add(time.Minute))
	require.ErrorIs(t, err, errDrift)
}

// TestPermitRecords 清单或演练有一处不合规就不签。
func TestPermitRecords(t *testing.T) {
	for note, change := range badInventories {
		s := newSigning(t)
		m := s.inventory.(manifest)
		change(&m)
		s.inventory = m
		s.requireRefused(t, note)
	}
	// 演练结果同样逐项改坏。
	for note, change := range badRehearsals {
		s := newSigning(t)
		r := s.rehearsal.(rehearsal)
		change(&r)
		s.rehearsal = r
		s.requireRefused(t, note)
	}
	checkRawRecords(t)
}

// badInventories 每项只改坏清单里的一处。
var badInventories = map[string]func(*manifest){
	"已有企业":      func(m *manifest) { m.Tenants = 1 },
	"已经装完":      func(m *manifest) { m.Stage = "0011" },
	"装了一半":      func(m *manifest) { m.Stage = "PARTIAL" },
	"结构不符":      func(m *manifest) { m.Fingerprint = syntheticDigest("d") },
	"装在 public": func(m *manifest) { m.Schema = "public" },
	// 版本、账号和名称都来自别的机器，也要逐项核对。
	"大版本不同":  func(m *manifest) { m.Server = 160004 },
	"程序版本不同": func(m *manifest) { m.Target = syntheticDigest("d") },
	"没有停用账号": func(m *manifest) { m.Retired = nil },
	"停用账号为空": func(m *manifest) { m.Retired = []string{""} },
	"名称带控制符": func(m *manifest) { m.Installer = "hrm_app\x1b[2K" },
	"库名为空":   func(m *manifest) { m.Database = "" },
	"种类不对":   func(m *manifest) { m.Kind = kindRehearsal },
}

// badRehearsals 每项只改坏演练结果里的一处。
var badRehearsals = map[string]func(*rehearsal){
	"起点不符":   func(r *rehearsal) { r.Empty = syntheticDigest("d") },
	"终点不符":   func(r *rehearsal) { r.Guarded = syntheticDigest("d") },
	"缺少中间结构": func(r *rehearsal) { r.Created = "" },
	"指纹格式不对": func(r *rehearsal) { r.Installed = "zz" },
	"种类不对":   func(r *rehearsal) { r.Kind = kindInventory },
}

// checkRawRecords 文件拿反、夹带字段、多份内容、超长和缺文件都拒绝。
func checkRawRecords(t *testing.T) {
	t.Helper()
	s := newSigning(t)
	s.inventory, s.rehearsal = s.rehearsal, s.inventory
	s.requireRefused(t, "两份文件拿反")
	good, err := json.Marshal(newSigning(t).inventory)
	require.NoError(t, err)
	// 在合规内容前后夹带别的东西。
	for _, raw := range []string{"", "{}", string(good) + "{}", `{"extra":1,` + string(good[1:]), string(good) + strings.Repeat(" ", maxRecord)} {
		s = newSigning(t)
		s.inventory = raw
		s.requireRefused(t, "清单内容不合规")
	}
}

// TestPermitKeyFile 私钥文件必须是权限 600 的普通文件，报错不带路径和内容。
func TestPermitKeyFile(t *testing.T) {
	for _, mode := range []os.FileMode{0o644, 0o640, 0o660, 0o604, 0o400, 0o700} {
		s := newSigning(t)
		require.NoError(t, os.Chmod(s.keyFile, mode))
		s.requireRefused(t, mode.String())
	}
	s := newSigning(t)
	link := filepath.Join(t.TempDir(), "link.pem")
	require.NoError(t, os.Symlink(s.keyFile, link))
	// 符号链接、目录和不存在的文件都不算普通文件。
	for _, path := range []string{link, t.TempDir(), filepath.Join(t.TempDir(), "missing.pem"), ""} {
		s.keyFile = path
		s.requireRefused(t, "不是普通文件")
		_, err := readKey(path)
		require.ErrorIs(t, err, errKeyFile)
		requireClean(t, err.Error(), path)
	}
}

// TestPermitKeyContent 只认一份 Ed25519 私钥，别的内容都拒绝。
func TestPermitKeyContent(t *testing.T) {
	s := newSigning(t)
	good, err := os.ReadFile(s.keyFile)
	require.NoError(t, err)
	for _, raw := range []string{"", "secret-text", string(good) + string(good), "note\n" + string(good), strings.Replace(string(good), "PRIVATE", "PUBLIC", 2),
		base64.StdEncoding.EncodeToString(s.private), string(good) + strings.Repeat("\n", maxRecord)} {
		require.NoError(t, os.WriteFile(s.keyFile, []byte(raw), 0o600))
		s.requireRefused(t, "私钥内容不合规")
	}
	// 别的算法即使格式正确也不能用。
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	writeKey(t, s.keyFile, other)
	s.requireRefused(t, "算法不对")
}

// TestPermitKeySource 私钥只能来自文件。写进参数或环境变量都不行，报错也不复述。
func TestPermitKeySource(t *testing.T) {
	s := newSigning(t)
	text := base64.StdEncoding.EncodeToString(s.private)
	for _, name := range []string{"PLAT_PER_SIGN_KEY", "PLAT_PER_PRIVATE_KEY", "PLAT_PER_KEY"} {
		t.Setenv(name, text)
	}
	// 直接把私钥当作文件名，或者用没有定义的参数传入。
	s.keyFile = text
	s.requireRefused(t, "私钥写在参数里")
	s = newSigning(t)
	text = base64.StdEncoding.EncodeToString(s.private)
	for _, more := range [][]string{{"-private=" + text}, {"-minutes", text}, {text}} {
		s.more = more
		s.requireRefused(t, "多余参数")
	}
}

// TestPermitOffline 签发不打开数据库，即使环境里留有连接串。
func TestPermitOffline(t *testing.T) {
	secret := rand.Text()
	t.Setenv("PLAT_DSN", "postgres://hrm_app:"+secret+"@127.0.0.1:1/hrm_trial")
	t.Setenv("PLAT_TEST_DSN", "postgres://per_test:"+secret+"@127.0.0.1:1/plat_test")
	out, tip, err := newSigning(t).run(t)
	require.NoError(t, err)
	require.NotEmpty(t, out)
	requireClean(t, out+tip, secret, "postgres://")
}

// TestPermitUsage 没有子命令、子命令不对或缺少文件时只给用法。
func TestPermitUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"sign"}, {"inventory"}, {"inventory", "-retired", ""}, {"inventory", "-retired", "a b"},
		{"inventory", "extra"}, {"rehearse", "extra"}} {
		var out, tip bytes.Buffer
		c := command{in: strings.NewReader(""), out: &out, tip: &tip, env: func(string) string { return "" }}
		require.ErrorIs(t, c.run(t.Context(), args), errUsage, args)
		require.Empty(t, out.String()+tip.String())
	}
}

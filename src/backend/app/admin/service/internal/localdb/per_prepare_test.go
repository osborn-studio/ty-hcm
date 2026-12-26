// 在自建随机模式内验证持久库的安装入口，任何失败都不泄露审批材料。
package localdb

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// perInstallFixture 仅对本用例创建的独立模式模拟持久库，原关闭函数始终执行。
func perInstallFixture(t *testing.T) *Database {
	t.Helper()
	d, err := OpenTest(t.Context(), os.Getenv("PLAT_TEST_DSN"))
	if err != nil {
		t.Fatal("无法建立隔离夹具")
	}
	t.Cleanup(d.Close)
	return &Database{db: d.db, Client: d.Client}
}

// TestPER0003NoPermission 没有受控清单时不得触发 Ent 的任何建表。
func TestPER0003NoPermission(t *testing.T) {
	d := perInstallFixture(t)
	t.Setenv("PLAT_PER_PERMIT", "")
	if d.Prepare(t.Context()) == nil {
		t.Fatal("未授权安装未被阻断")
	}
	assertPEREmpty(t, d)
}

// assertPEREmpty 检查实际目录，不能仅凭返回错误认定未写。
func assertPEREmpty(t *testing.T, d *Database) {
	t.Helper()
	var n int
	err := d.db.QueryRowContext(t.Context(), "SELECT count(*) FROM pg_class WHERE relnamespace=current_schema()::regnamespace").Scan(&n)
	if err != nil || n != 0 {
		t.Fatal("拒绝前已发生目录变化")
	}
}

// perPermitFixture 创建合成的旧写者隔离证据和当前模式校验清单。
func perPermitFixture(t *testing.T, d *Database) migrations.PERPermit {
	t.Helper()
	role := "retired_" + rand.Text()
	if _, err := d.db.ExecContext(t.Context(), "CREATE ROLE "+pq.QuoteIdentifier(role)+" NOLOGIN"); err != nil {
		t.Fatal("合成停写身份失败")
	}
	t.Cleanup(func() {
		if _, err := d.db.Exec("DROP ROLE " + pq.QuoteIdentifier(role)); err != nil {
			t.Error("未回收停写身份")
		}
	})
	// 取真实库、模式及会话身份绑定本次清单。
	p := migrations.PERPermit{Expires: time.Now().Add(time.Hour).Unix()}
	p.Fence = migrations.PERFence{Version: "0010", Frozen: true, Retired: []string{role}}
	err := d.db.QueryRowContext(t.Context(), "SELECT current_database(),current_schema(),session_user").Scan(&p.Database, &p.Schema, &p.Fence.Installer)
	if err != nil {
		t.Fatal("未读取安装范围")
	}
	return p
}

// signPERPermit 使用临时密钥签发测试许可，无文件和外部依赖。
func signPERPermit(t *testing.T, p migrations.PERPermit) {
	t.Helper()
	key, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal("生成合成签名密钥失败")
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal("合成清单编码失败")
	}
	// 每次签发使用新的回执位置，避免历史文件影响验证。
	enc := base64.StdEncoding.EncodeToString
	t.Setenv("PLAT_PER_RECEIPT", filepath.Join(t.TempDir(), "result.json"))
	t.Setenv("PLAT_PER_VERIFY_KEY", enc(key))
	t.Setenv("PLAT_PER_PERMIT", enc(data)+"."+enc(ed25519.Sign(private, data)))
}

// TestPER0003InstallProof 验错密钥、恢复证据及建表后实际目录偏离均须阻断。
func TestPER0003InstallProof(t *testing.T) {
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	t.Setenv("PLAT_PER_VERIFY_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if d.Prepare(t.Context()) == nil {
		t.Fatal("错误密钥放行安装")
	}
	assertPEREmpty(t, d)
	// 恢复差异使用有效签名，单独验证账面核对。
	bad := p
	bad.Restored.Fingerprint = p.Created
	signPERPermit(t, bad)
	if d.Prepare(t.Context()) == nil {
		t.Fatal("恢复副本不符仍放行安装")
	}
	assertPEREmpty(t, d)
	assertPERPartial(t, d, p)
}

// rehearsePER 由另一随机模式取得建表、应用约束两个阶段的实际目录。
func rehearsePER(t *testing.T, d *Database) migrations.PERPermit {
	t.Helper()
	ref := perInstallFixture(t)
	p := perPermitFixture(t, d)
	p.Before = perRead(t, d)
	p.Restored = perRead(t, ref)
	if err := migrations.CreatePERCompatible(t.Context(), ref.Client.Schema); err != nil {
		t.Fatal("演练建表失败")
	}
	// 分别记录两次提交的结构，不能混用指纹。
	p.Created = perRead(t, ref).Fingerprint
	if err := migrations.Apply(t.Context(), ref.db); err != nil {
		t.Fatal("演练安装失败")
	}
	p.Installed = perRead(t, ref).Fingerprint
	return p
}

// perRead 真实回读目录，拒绝空的摘要。
func perRead(t *testing.T, d *Database) migrations.PERInventory {
	t.Helper()
	v, err := migrations.CapturePER(t.Context(), d.db)
	if err != nil || len(v.Fingerprint) != 64 {
		t.Fatal("读取结构指纹失败")
	}
	return v
}

// assertPERPartial 人为提供不相符的建表清单，必须在 Apply 前停下，重启也不能绕过。
func assertPERPartial(t *testing.T, d *Database, p migrations.PERPermit) {
	t.Helper()
	wrong := p
	wrong.Created = p.Installed
	signPERPermit(t, wrong)
	if d.Prepare(t.Context()) == nil {
		t.Fatal("目录漂移未拒绝")
	}
	// 建表结果必须留下，补充约束不得生效。
	got := perRead(t, d)
	if got.Stage != "PARTIAL" || got.Fingerprint != p.Created {
		t.Fatal("未保留实际中间结构或已越过 Apply")
	}
	signPERPermit(t, p)
	if d.Prepare(t.Context()) == nil || perRead(t, d).Fingerprint != got.Fingerprint {
		t.Fatal("部分成功后允许旧清单重启")
	}
}

// TestPER0003ApprovedInstall 只有同构演练和复核全部成功才允许新安装。
func TestPER0003ApprovedInstall(t *testing.T) {
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	if err := d.Prepare(t.Context()); err != nil {
		t.Fatal("合法安装被拒绝", err)
	}
	// 安装完成后，原空库许可必须失效。
	if x := perRead(t, d); x.Stage != "0010" || x.Fingerprint != p.Installed {
		t.Fatal("目标目录不符")
	}
	signPERPermit(t, p)
	if d.Prepare(t.Context()) == nil {
		t.Fatal("旧阶段许可可重放")
	}
}

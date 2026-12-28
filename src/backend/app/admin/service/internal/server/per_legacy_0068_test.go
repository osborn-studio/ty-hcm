// 0068 已批旧单只承接冻结指令，数据库独立拒绝退役身份重连。
package server_test

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0068Legacy 重启前后同一终止请求只核销原指令一次。
func TestPER0068Legacy(t *testing.T) {
	a, officer, ready := legacyReady18(t, "CANCELLED")
	ctx := viewer.NewSystemViewerContext(t.Context())
	original := a.db.Client.HcmExecution.Query().OnlyX(ctx)
	a.checker.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 403)
	blocked := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	held18(t, a)
	q := endRequest(blocked)
	approvalConfirm(t, officer, q)
	checkClosed18(t, a)
	// 重建服务和办理会话，回查仍须沿用同一指令和终止命令。
	restartSwitch18(t, a)
	officer = perLoginHTTP(t, a.fixture, officer.login)
	before := legacyCounts18(t, a.fixture)
	officer.call(t, approvalPath+"change", q, 200)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("旧单重放重复记账")
	}
	checkClosed18(t, a)
	matchLegacy68(t, original, a.db.Client.HcmExecution.Query().OnlyX(ctx))
}

// TestPER0068Retired 新目录启用后用两种已停用的测试身份实际连接。
func TestPER0068Retired(t *testing.T) {
	r := freeze68(t, perFixture(t))
	snapshot := r.backup()
	defer clear(snapshot)
	ensure(t, r.activate(r.restore(snapshot)))
	r.denyRetired68()
}

// matchLegacy68 终止可以改变状态，不能换掉指令、原主体、冻结输入或义务。
func matchLegacy68(t *testing.T, a, b *ent.HcmExecution) {
	if a.ID != b.ID || a.RevisionID != b.RevisionID || a.InstructionKey == "" || a.InstructionKey != b.InstructionKey ||
		a.EffectKey == "" || a.EffectKey != b.EffectKey || a.InputDigest == "" || a.InputDigest != b.InputDigest ||
		a.InitiatorBindingID != b.InitiatorBindingID || a.HandlerCode != b.HandlerCode || b.TerminateCommandID == nil {
		t.Fatal("旧批准单未沿用原批准依据和唯一终止命令")
	}
}

// denyRetired68 两个角色均由本例创建，合成口令有效，拒绝必须来自 NOLOGIN。
func (r *run68) denyRetired68() {
	t := r.t
	if len(r.fence.Retired) != 2 {
		t.Fatal("缺少退役角色")
	}
	one, two := r.fence.Retired[0], r.fence.Retired[1]
	password := rand.Text()
	// 只变更上述测试身份，保持禁止登录，不接触安装者口令。
	sqlText := "ALTER ROLE " + pq.QuoteIdentifier(one) + " PASSWORD " + pq.QuoteLiteral(password) +
		"; ALTER ROLE " + pq.QuoteIdentifier(two) + " PASSWORD " + pq.QuoteLiteral(password)
	_, err := r.db.ExecContext(t.Context(), sqlText)
	ensure(t, err)
	ensure(t, migrations.VerifyPERFence(t.Context(), r.db, r.fence))
	retiredLogin68(t, one, password)
	retiredLogin68(t, two, password)
	ensure(t, r.db.PingContext(t.Context()))
}

// retiredLogin68 只取本例已核对的回环地址，拒绝把断连、口令错误当作退役生效。
func retiredLogin68(t *testing.T, role, password string) {
	target, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	ensure(t, err)
	if target.Hostname() != "127.0.0.1" || target.Port() == "" || target.Path != "/plat_test" {
		t.Fatal("测试目标错误")
	}
	u := url.URL{Scheme: "postgres", Host: target.Host, Path: target.Path, User: url.UserPassword(role, password), RawQuery: "sslmode=disable&connect_timeout=5"}
	db, err := sql.Open("postgres", u.String())
	ensure(t, err)
	failure := db.PingContext(t.Context())
	ensure(t, db.Close())
	var pg *pq.Error
	if !errors.As(failure, &pg) || pg.Code != "28000" {
		t.Fatal("退役身份未由登录资格拒绝")
	}
}

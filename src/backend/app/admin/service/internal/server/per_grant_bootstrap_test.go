// 正式清点需要真实首管批准原件，沿用平台初始化同一账号、预设和管理范围。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// approvedEnterprise 预置未绑定的正式首管，核准记录由 adminseed 在原账套生成。
func approvedEnterprise(t *testing.T) *fixture {
	t.Helper()
	db := startDB(t)
	key, secret := rand.Text()[:16], rand.Text()
	seedGrantAdmin(t, db, secret)
	data, err := crypto.AesEncrypt([]byte(secret), []byte(key), []byte(key))
	ensure(t, err)
	login := object{"username": "operator", "password": base64.StdEncoding.EncodeToString(data), "grant_type": "password"}
	f := &fixture{db: db, login: login, key: key}
	f.restart()
	f = selectableBook(t, workspaceFrom(t, f))
	bookOrgSample(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	return f
}

// seedGrantAdmin 与原平台预设相同，只增加原批准及首管真实管理范围。
func seedGrantAdmin(t *testing.T, db *localdb.Database, secret string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	a, err := localdb.AccountInTx(ctx, tx, "operator", secret)
	ensure(t, err)
	ensure(t, roles.EnsurePresetsInTx(ctx, tx, a.TenantID))
	role, err := localdb.BindInTx(ctx, tx, a)
	ensure(t, err)
	// 仍使用原前置的业务日历和有效期间。
	from := time.Now().UTC().Add(-24 * time.Hour)
	_, err = adminseed.Create(ctx, tx, adminseed.Input{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID,
		RoleID: role, Code: "source", Name: "独立测试账套", TimeZone: "Asia/Shanghai", Evidence: "合成首管理由",
		From: from, Until: from.Add(72 * time.Hour)})
	ensure(t, err)
	ensure(t, tx.Commit())
}

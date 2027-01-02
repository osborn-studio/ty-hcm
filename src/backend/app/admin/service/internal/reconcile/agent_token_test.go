// 令牌表在第二步安装才有：装好以后必须参加对账，没装时不影响旧库的对账。
package reconcile

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// addToken 写一个虚构令牌，返回编号。
func addToken(ctx context.Context, db *ent.Client, a localdb.Account) int64 {
	now := time.Now().UTC()
	return db.HcmAgentToken.Create().SetTenantID(int64(a.TenantID)).SetUserID(int64(a.UserID)).SetMembershipID(1).
		SetAccountEpoch(1).SetCredentialMark(strings.Repeat("a", 64)).SetTokenDigest(strings.Repeat("b", 64)).
		SetDeviceName("测试电脑").SetChannel("cli").SetScopes([]string{"profile:self"}).
		SetCreatedAt(now).SetExpiresAt(now.Add(time.Hour)).SaveX(ctx).ID
}

// installedDB 在测试库里真装两步，第二步才建令牌表。
func installedDB(ctx context.Context, t *testing.T) *localdb.Database {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供隔离测试库")
	}
	db, err := localdb.OpenTest(ctx, dsn)
	check(t, err)
	t.Cleanup(db.Close)
	_, err = db.RehearsePER(ctx)
	check(t, err)
	return db
}

// TestSnapshotToken 完整装好的库里新增一个令牌，对账要能指出来。
func TestSnapshotToken(t *testing.T) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := installedDB(ctx, t)
	a, err := db.Account(ctx, "synthetic", rand.Text())
	check(t, err)
	before, err := Capture(ctx, db.Client)
	check(t, err)
	row := addToken(ctx, db.Client, a)
	after, err := Capture(ctx, db.Client)
	check(t, err)
	// 只多这一行，别的表没有变化。
	diff := Compare(before, after)
	if len(diff.Added) != 1 || diff.Added[0] != (Key{Table: "hcm_agent_token", ID: row}) || len(diff.Changed)+len(diff.Missing) != 0 {
		t.Fatal(diff)
	}
}

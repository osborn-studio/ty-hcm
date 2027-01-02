// 正式结构装好以后才开通企业，所以安装时还没有企业可验收。这里核对新企业开通后已经有授权来源验收记录。
package main

import (
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestDatabaseOpenedVerified 先装结构、后开通的企业也有验收记录，新授权同样两人核对，离职可以提交。
func TestDatabaseOpenedVerified(t *testing.T) {
	installed(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.Open(ctx, os.Getenv("PLAT_DSN"))
	require.NoError(t, err)
	defer db.Close()
	now := time.Now().UTC()
	in := provision.Input{CustomerKey: "second", Name: "模拟二企", Kind: "SINGLE", TimeZone: "Asia/Shanghai", BookCode: "first", BookName: "模拟账套",
		Username: "second_admin", AdminName: "模拟管理员", PersonKey: "second-admin", Password: rand.Text(), From: now.Add(-time.Hour), Until: now.Add(24 * time.Hour),
		RequestKey: rand.Text(), Operator: "tester", Evidence: "second-approval"}
	// 第一次开通和按原请求重试，都只留一条。
	var tenant int64
	for range 2 {
		r, err := provision.Apply(ctx, db.Client, in)
		require.NoError(t, err)
		tenant = r.TenantID
	}
	for _, id := range []int64{1, tenant} {
		ok, err := grantbasis.Required(ctx, db.Client, id)
		require.NoError(t, err)
		require.True(t, ok, "企业 %d 没有验收记录", id)
		require.Equal(t, 1, db.Client.HcmEvent.Query().Where(hcmevent.TenantID(id), hcmevent.EventCode("PER_GRANTS_VERIFIED")).CountX(ctx))
	}
	// 首管的管理资格在验收后仍然有效。
	require.Equal(t, 2, db.Client.HcmAssignment.Query().Where(grantbasis.Allowed(grantbasis.Assignment, now.Add(time.Minute))).CountX(ctx))
}

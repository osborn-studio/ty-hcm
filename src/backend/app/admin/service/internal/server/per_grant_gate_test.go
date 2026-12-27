// 只有正式切换且完成原账套清点才启用严格核权，不看旧入口开关。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERGrantGate 兼容期原账号可用，正式切换后不得在缺证时另授。
func TestPERGrantGate(t *testing.T) {
	t.Setenv(legacySwitch18, "")
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	grantDocument(t, directApproval(t, f, q))
	directCommit(t, f, q)
	other := directLogin(t, f, login)
	profileCount(t, other, 1)
	guardDocket14(t, f)
	profileCount(t, other, 1)
	// 单独改旧入口配置不能改变授权清点状态。
	t.Setenv("PLAT_GRANT_BASIS_FILE", "")
	missing := directRequest(t, f, id, "GRANT")
	missing["objectId"] = "b"
	f.call(t, accessRoot+"preview", missing, 200)
	f.call(t, accessRoot+"apply", missing, 409)
	require.Equal(t, 1, f.db.Client.HcmDirectGrant.Query().CountX(viewer.NewSystemViewerContext(t.Context())))
}

// TestPERGrantExpired 保留原件的情况下结束核准来源，旧令牌和模拟同时失去该项。
func TestPERGrantExpired(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	grantDocument(t, directApproval(t, f, q))
	directCommit(t, f, q)
	other := directLogin(t, f, login)
	guardDocket14(t, f)
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := f.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.SourceKey("DIRECT_GRANT")).OnlyX(ctx)
	require.Equal(t, "INDEPENDENT", b.State)
	// 来源截止时不需要等待后台轮询，也不改原直授的预约时间。
	f.db.Client.HcmPerGrantBasis.UpdateOne(b).SetEndAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	directSim(t, f, object{"userId": id, "caseId": "view1"}, false)
	other.call(t, accessRoot+"mine", nil, 403)
}

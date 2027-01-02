// 同一家门店只能有一份启用日期。第二份在核对时就拒绝，不能等到交名单才发现用哪一份。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERConfigEnableOnce 换一个规则键再登记同一家门店，可以准备，核对不通过，原来那份照常有效。
func TestPERConfigEnableOnce(t *testing.T) {
	a := ruleOffice11(t)
	guardDocket14(t, a.fixture)
	first := a.publish11(t, a.publication11(t, "APPROVAL", "ENABLE", object{"employerKey": "co1", "enabledFrom": "2028-01-01"}), 0)
	again := a.publication11(t, "APPROVAL", "ENABLE", object{"employerKey": "co1", "enabledFrom": "2028-01-01"})
	again.Draft.Key = "go-live-again"
	id := configTwice11(t, configActor11(t, a.reader), again)
	_, err := configActor11(t, a.checker).ConfigurePolicy(t.Context(), policyDecision11(t, a, id, 0))
	require.ErrorIs(t, err, roles.ErrConflict)
	ctx := viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, "REQUESTED", a.db.Client.HcmPerPolicy.GetX(ctx, id).State)
	require.Equal(t, "CONFIRMED", a.db.Client.HcmPerPolicy.GetX(ctx, first).State)
}

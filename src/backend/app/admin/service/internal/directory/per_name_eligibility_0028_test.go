// 已核结论由实际办理人承担，来源变化不能造成身份替换。
package directory

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
)

// TestPER0028NameReviewerEligible 只认实际核对人尚有的完整授权，别的核对人不能接续其结论。
func TestPER0028NameReviewerEligible(t *testing.T) {
	member, binding, actor, old := int64(12), int64(55), "reviewer", "original"
	row := &ent.HcmPerReview{CheckMemberID: &member, CheckBindingID: &binding, CheckActorKey: &actor, SourceKey: &old}
	current := perstore.NameSource{Actor: flow.Actor{MemberID: 12, BindingID: 55, PersonKey: "reviewer"}, Source: "other", Digest: "valid"}
	require.False(t, NameReviewerEligible(row, nil))
	require.True(t, NameReviewerEligible(row, []perstore.NameSource{current}))
	// 当前来源重建已经核过范围与回避，仍须校验历史实际身份。
	for _, other := range []flow.Actor{{MemberID: 11, BindingID: 55, PersonKey: actor}, {MemberID: 12, BindingID: 12, PersonKey: actor}, {MemberID: 12, BindingID: 55, PersonKey: "other"}} {
		changed := current
		changed.Actor = other
		require.False(t, NameReviewerEligible(row, []perstore.NameSource{changed}))
	}
	row.CheckPrincipalKey = &actor
	require.False(t, NameReviewerEligible(row, []perstore.NameSource{current}))
}

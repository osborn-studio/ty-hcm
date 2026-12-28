// 换卡不能下发没有合格来源的待核。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0027EmptySources 最后一道入池检查在写入前即拒绝空集。
func TestPER0027EmptySources(t *testing.T) {
	row := &ent.HcmPerReview{Kind: "CARD", Generation: 1}
	require.Error(t, IssueCardPool(t.Context(), &ent.Tx{}, row, nil))
}

// 送审与审批复验时必须保留同名资料依赖错误。
package directory

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"testing"
)

// TestPER0028ApprovalDependencies 缺少资料仓储不能作为没有同名依据放行。
func TestPER0028ApprovalDependencies(t *testing.T) {
	a, d := docketFixture14()
	a.workSession = &workSession{ctx: t.Context()}
	require.ErrorIs(t, a.compareEntryNames(&perstore.Takeover{Docket: d}), data.ErrPERDependency)
}

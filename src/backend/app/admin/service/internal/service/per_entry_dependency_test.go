// 缺失的组织接入不得映射为无权或参数错误。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
)

// TestPER0023Unavailable 依赖未就绪保持可重试的人员错误。
func TestPER0023Unavailable(t *testing.T) {
	status := personnelStatus(data.ErrPERDependency)
	require.EqualValues(t, 503, status.Code)
	require.Equal(t, "PER_UNAVAILABLE", status.Reason)
}

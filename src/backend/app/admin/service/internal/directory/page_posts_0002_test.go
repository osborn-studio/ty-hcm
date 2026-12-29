// 选择资料上级人数规则。
package directory

import (
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"testing"
)

// TestPERPage0002Supervisors 只有恰好一人时才带出默认上级。
func TestPERPage0002Supervisors(t *testing.T) {
	p := &api.EntryPostOption{}
	suggestManagers(p, nil)
	require.Empty(t, p.Supervisor)
	require.False(t, p.ChooseSupervisor)
	// 唯一建议与多候选互斥。
	suggestManagers(p, []string{"a"})
	require.Equal(t, "a", p.Supervisor)
	suggestManagers(p, []string{"a", "b"})
	require.Empty(t, p.Supervisor)
	require.True(t, p.ChooseSupervisor)
	require.Len(t, p.Suggested, 2)
}

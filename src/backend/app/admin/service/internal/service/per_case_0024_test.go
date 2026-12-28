// 用户管理核实失败或非本人操作时，禁止进入设密与发行。
package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// activationDenied 模拟没有用户管理核实凭据的经办人。
type activationDenied struct{}

// VerifyActivation 未经平台当面核实不得接收凭据。
func (activationDenied) VerifyActivation(context.Context, *ent.Tx, ActivationClaim) (data.Activation, error) {
	return data.Activation{}, roles.ErrForbidden
}

// TestPER0024HRDenied 经办人无权领票、设密、查消费记录。
func TestPER0024HRDenied(t *testing.T) {
	s := ActivationService{Platform: activationDenied{}}
	tx := &ent.Tx{}
	ticket, err := s.Issue(t.Context(), tx)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Empty(t, ticket.Token)
	require.ErrorIs(t, s.Consume(t.Context(), tx, ActivationInput{}), roles.ErrForbidden)
	used, err := s.Used(t.Context(), tx, 2)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.False(t, used)
}

// 同名核查复用原件服务的分块输出与中断处理，单独签署同名用途。
package localdb

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
)

// TestPER0028NameTransfer 传输不足不发键，成功后同名展示与审批展示仍分开。
func TestPER0028NameTransfer(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	id := f.copy28(t, s, q, raw)
	a := f.nameAccess28(q, s)
	req, err := a.Request(f.ctx, id)
	require.NoError(t, err)
	reader := service.NameDisplay{Access: a}
	key, err := reader.Download(f.ctx, req, func(context.Context, []byte) (int, error) { return 0, nil })
	require.Error(t, err)
	require.Empty(t, key)
	// 正确传完后只认本次核查，不能同时为审批打勾。
	key, err = reader.Download(f.ctx, req, func(_ context.Context, p []byte) (int, error) { return len(p), nil })
	require.NoError(t, err)
	ticket := per.ViewTicket{Request: req, ReadKey: key}
	require.Error(t, (service.ViewService{Store: a.Repo()}).Displayed(f.ctx, ticket))
	require.NoError(t, reader.Displayed(f.ctx, ticket))
	require.Error(t, reader.Displayed(f.ctx, ticket))
}

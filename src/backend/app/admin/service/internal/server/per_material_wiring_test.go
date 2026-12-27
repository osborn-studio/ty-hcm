// HTTP 装配必须在接收请求前发现缺失的用途判定和分块互斥。
package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0043MaterialStartup 独立缺失任一必需能力均须在注册路由前报错。
func TestPER0043MaterialStartup(t *testing.T) {
	for _, missing := range []string{"clock", "scopes", "parts"} {
		w := server.PersonnelMaterials()
		switch missing {
		case "clock":
			w.Uses.Clock = nil
		case "scopes":
			w.Uses.Scopes = nil
		case "parts":
			w.Jobs.WithParts = nil
		}
		// 尚未注册路由或替换平台仓储就必须失败。
		svc := &service.Platform{}
		srv, err := server.PersonnelServer(svc, &ent.Client{}, &data.PersonnelKeys{}, w)
		require.Error(t, err)
		require.Nil(t, srv)
		require.Nil(t, svc.Materials)
	}
}

// TestPER0043MaterialCallbacks 重启保留授权、会话与后台调度，不替业务层发放新的资格。
func TestPER0043MaterialCallbacks(t *testing.T) {
	r := data.SecretRepo{}
	r.Session.UserID = 42
	r.Authorize = func(context.Context, *ent.Tx, data.SecretRead) (string, error) { return "", context.Canceled }
	r.AuthorizeExport = func(context.Context, *ent.Tx, data.PhoneExportCheck) (map[data.ExportPhoneRow]bool, error) {
		return nil, context.Canceled
	}
	r.Jobs.Retire = func(context.Context, *ent.Tx, data.KeyEdition) (*ent.HcmExecution, error) {
		return nil, context.Canceled
	}
	r.Jobs.Sweep = func(context.Context, *ent.Tx, int64) (*ent.HcmExecution, error) { return nil, context.Canceled }
	svc := &service.Platform{Materials: func(int64) data.SecretRepo { return r }}
	server.NewPersonnelHTTP(svc, &ent.Client{}, &data.PersonnelKeys{})
	// 原授权及维护入口仍在，未装的互斥由正式服务补齐。
	got := svc.Materials(1)
	require.Equal(t, r.Session, got.Session)
	require.NotNil(t, got.Authorize)
	require.NotNil(t, got.AuthorizeExport)
	require.NotNil(t, got.Jobs.Retire)
	require.NotNil(t, got.Jobs.Sweep)
	require.NotNil(t, got.Jobs.WithParts)
}

// TestPER0043PartFence 两次独立装配在同一企业互斥，其他企业及前次退出后可进入。
func TestPER0043PartFence(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a, b := server.PersonnelMaterials().Jobs, server.PersonnelMaterials().Jobs
	count := 0
	consume := func(context.Context) error { count++; return nil }
	require.NoError(t, a.WithParts(t.Context(), 1, func(ctx context.Context) error {
		deadline, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		require.ErrorIs(t, b.WithParts(deadline, 1, consume), context.DeadlineExceeded)
		return b.WithParts(ctx, 2, consume)
	}))
	require.NoError(t, b.WithParts(t.Context(), 1, consume))
	require.Equal(t, 2, count)
}

// TestPER0043MaterialRestart 新人完成填写后重启正式 HTTP，无单独注入的用途判断仍能复查原件。
func TestPER0043MaterialRestart(t *testing.T) {
	x := startFormal0037(t)
	a := x.waiting0043(t)
	f := a.officer
	f.platform.Materials = nil
	f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, x.keys)
	r := f.platform.Materials(1)
	require.IsType(t, data.RetentionRepo{}, r.Uses.Clock)
	require.NotNil(t, r.Uses.Scopes)
	require.NotNil(t, r.Jobs.WithParts)
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "本人和门店已确认未到岗"
	require.Equal(t, "TERMINATED", approvalConfirm(t, f, q)["execution"])
	require.Equal(t, "CANCELLED", x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID).Stage)
}

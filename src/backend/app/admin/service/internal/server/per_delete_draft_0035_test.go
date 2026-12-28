// 在停用旧发单入口后，只有未发给员工的首稿能直接删除。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0035DeleteDraftHTTP 先保存有内容、带照片的存量草稿，切换后从正式入口删除。
func TestPER0035DeleteDraftHTTP(t *testing.T) {
	a := legacyFixture18(t)
	first := a.reader.call(t, draftPath+"create", draftCreate(), 200)
	saved := a.reader.call(t, draftPath+"save", draftSave(first, "staffNo", "009871"), 200)
	draft := a.reader.call(t, draftPath+"upload", draftFile(saved, draftImage(t)), 200)
	cutover18(t, a)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	file := db.File.Query().OnlyX(ctx)
	name := filepath.Join(os.Getenv("PLAT_PER_MATERIAL_DIR"), *file.FileGUID)
	// 非经办和过版删除都不能触碰旧资料。
	q := draftTarget(saved)
	q["requestId"], q["confirm"] = rand.Text(), true
	a.checker.call(t, draftPath+"void", q, 403)
	a.reader.call(t, draftPath+"void", q, 409)
	require.FileExists(t, name)
	q["expectedVersion"] = draft["version"]
	a.deleteAndReplay35(t, q, draft)
	require.NoFileExists(t, name)
}

// deleteAndReplay35 同号重复和原人查询只能看到作废回执，不能读到草稿或材料。
func (a *approvalEnv) deleteAndReplay35(t *testing.T, q, draft object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	events := db.HcmEvent.Query().IDsX(ctx)
	got := a.reader.call(t, draftPath+"void", q, 200)
	require.Equal(t, "VOID", got["state"])
	require.Contains(t, got, "data")
	require.Nil(t, got["data"])
	require.Equal(t, []any{}, got["materials"])
	require.Equal(t, got, a.reader.call(t, draftPath+"void", q, 200))
	require.Equal(t, got, a.reader.call(t, draftPath+"read", draftTarget(draft), 200))
	// 原有事件仍在，删除操作只记一次。
	require.Equal(t, len(events), db.HcmEvent.Query().Where(hcmevent.IDIn(events...)).CountX(ctx))
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	require.Equal(t, 1, db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).CountX(ctx))
	a.checkDeleted35(t)
}

// checkDeleted35 业务表和附件引用都不能继续提供员工资料。
func (a *approvalEnv) checkDeleted35(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	rev := db.HcmRevision.Query().OnlyX(ctx)
	require.Equal(t, "VOID", rev.ApprovalState)
	require.NotContains(t, string(rev.Payload), "009871")
	var payload object
	require.NoError(t, json.Unmarshal(rev.Payload, &payload))
	require.Empty(t, payload["Data"])
	require.False(t, db.HcmFileRef.Query().Where(hcmfileref.RemovedAtIsNil()).ExistX(ctx))
	require.Zero(t, db.HcmPerEntryAccess.Query().CountX(ctx))
}

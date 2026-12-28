// 工资卡只有一张当前照片，更换时必须沿用首次归单的槽位序号。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0027CardSlot 非默认序号首次可用，错序号或跳版在受理字节前拒绝。
func TestPER0027CardSlot(t *testing.T) {
	c := newCardCase27(t)
	raw := draftImage(t)
	base := cardUploadBase27(c.uploadInput27(1, raw))
	base["sequence"] = 7
	first := runMaterialUpload27(t, c.x.reader, base, raw)
	c.rejectCardSlot27(t, 8, 1)
	c.rejectCardSlot27(t, 8, 2)
	c.rejectCardSlot27(t, 7, 3)
	// 同槽位下一版继续归入原修订。
	next := cardUploadBase27(c.uploadInput27(2, raw))
	next["sequence"] = 7
	second := runMaterialUpload27(t, c.x.reader, next, raw)
	require.Equal(t, first["revisionId"], second["revisionId"])
	require.Equal(t, "2", second["assetEdition"])
	require.NotEqual(t, first["assetId"], second["assetId"])
}

// rejectCardSlot27 冲突首传既不登记临时件，也不替换原照。
func (c cardCase27) rejectCardSlot27(t *testing.T, seq int, edition int64) {
	t.Helper()
	x := c.x
	db, ctx := x.db.Client, x.ctx
	uploads, assets := db.HcmPerUpload.Query().CountX(ctx), db.HcmPerAsset.Query().CountX(ctx)
	bad := cardUploadBase27(c.uploadInput27(edition, draftImage(t)))
	bad["phase"], bad["sequence"] = "BEGIN", seq
	code, out := postCard27(x.reader, materialPath27, bad)
	require.Equal(t, 409, code)
	require.Contains(t, out["message"], "沿用")
	require.Equal(t, uploads, db.HcmPerUpload.Query().CountX(ctx))
	require.Equal(t, assets, db.HcmPerAsset.Query().CountX(ctx))
}

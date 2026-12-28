// 目录扫描取消时不得继续删除后续批次。
package perstore

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// cancelPartDir 每批返回一个真实目录项，让第二次读取和停机同时发生。
type cancelPartDir struct {
	*os.File                    // 已打开的合成材料目录。
	stop     context.CancelFunc // 第二批返回前取消。
	seen     []string           // 真实返回的先后顺序。
}

// ReadDir 在两次读取之间保留普通目录流的行为。
func (d *cancelPartDir) ReadDir(_ int) ([]os.DirEntry, error) {
	rows, err := d.File.ReadDir(1)
	if len(rows) == 1 {
		d.seen = append(d.seen, rows[0].Name())
		if len(d.seen) == 2 {
			d.stop()
		}
	}
	return rows, err
}

// TestPER0057SweepCancelScan 第一批删除已完成，第二批返回时收到停机，不能继续删。
func TestPER0057SweepCancelScan(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	area := PartArea{Tenant: 1, Upload: 2}
	require.NoError(t, area.Put(area.NewKey(), []byte("one")))
	require.NoError(t, area.Put(area.VersionKey(1), []byte("two")))
	root, err := materialRoot()
	require.NoError(t, err)
	defer func() { require.NoError(t, root.Close()) }()
	file, err := root.Open(".")
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	// 测试不假设两种键名的物理返回顺序。
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := &cancelPartDir{File: file, stop: cancel}
	page := partPage{ctx: ctx, tenant: 1, ids: []int64{2}, failed: map[int64]error{}}
	require.ErrorIs(t, page.scanParts(root, dir), context.Canceled)
	require.Len(t, dir.seen, 2)
	_, err = area.Sealed(dir.seen[0])
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = area.Sealed(dir.seen[1])
	require.NoError(t, err)
}

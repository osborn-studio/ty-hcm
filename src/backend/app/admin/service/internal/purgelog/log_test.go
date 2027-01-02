// 清除记录文件的连续、落盘、单写和残缺识别，全部使用合成编号。
package purgelog

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newDir 每例独立的私有目录。
func newDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	require.NoError(t, os.Mkdir(dir, 0700))
	return dir
}

// sealed 合成封闭事件，水位由调用方指定。
func sealed(id, through int64) Event {
	return Event{ID: id, UID: "SYNTHETICUID", Item: "ASSET", Epoch: 1, Version: 2, Stage: "SEALED", Part: 1, Total: 1, Through: through,
		Revoked: []Use{{ID: id + 100, Version: 1}}}
}

// started 首次启用并写入一条已生效事件，返回目录。
func started(t *testing.T) string {
	t.Helper()
	dir := newDir(t)
	s, err := Open(dir)
	require.NoError(t, err)
	l, err := s.Create(t.Context(), 1)
	require.NoError(t, err)
	// 水位从一开始，首个事件必须是二。
	require.EqualValues(t, 1, l.Water())
	require.NoError(t, l.Append(sealed(7, 2)))
	require.NoError(t, l.Keep())
	require.NoError(t, l.Close())
	return dir
}

// journalPath 企业一的记录文件。
func journalPath(dir string) string { return filepath.Join(dir, "tenant-1.journal") }

// reopen 按正式入口重新核对整份记录。
func reopen(t *testing.T, dir string) (*Log, error) {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		return nil, err
	}
	l, err := s.Lock(t.Context(), 1)
	if err == nil {
		t.Cleanup(func() { _ = l.Close() })
	}
	return l, err
}

// TestPurgeLogChain 重开后水位、编号和已生效事件都还在，水位必须逐一递增。
func TestPurgeLogChain(t *testing.T) {
	l, err := reopen(t, started(t))
	require.NoError(t, err)
	require.EqualValues(t, 2, l.Water())
	require.NotEmpty(t, l.Mark())
	require.Equal(t, []Event{sealed(7, 2)}, l.Active())
	// 跳号和重号都不能写入。
	require.ErrorIs(t, l.Append(sealed(8, 4)), ErrEvent)
	require.ErrorIs(t, l.Append(sealed(8, 2)), ErrEvent)
	require.NoError(t, l.Append(sealed(8, 3)))
	require.Len(t, l.Pending(), 1)
	require.EqualValues(t, 3, l.Water())
}

// TestPurgeLogPrivate 文件只含编号，权限放宽或目录不合要求时拒绝使用。
func TestPurgeLogPrivate(t *testing.T) {
	dir := started(t)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	// 目录内每个文件都只允许本人读写。
	for _, e := range entries {
		info, err := e.Info()
		require.NoError(t, err)
		require.Zero(t, info.Mode().Perm()&0077, e.Name())
	}
	requireCodesOnly(t, dir)
	require.NoError(t, os.Chmod(journalPath(dir), 0644))
	_, err = reopen(t, dir)
	require.ErrorIs(t, err, ErrPrivate)
	// 文件收紧后目录放宽，同样拒绝。
	require.NoError(t, os.Chmod(journalPath(dir), 0600))
	require.NoError(t, os.Chmod(dir, 0755))
	_, err = Open(dir)
	require.ErrorIs(t, err, ErrPrivate)
}

// requireCodesOnly 类别不是固定代码时不落盘。
func requireCodesOnly(t *testing.T, dir string) {
	t.Helper()
	bad := sealed(8, 3)
	bad.Item = "合成姓名"
	l, err := reopen(t, dir)
	require.NoError(t, err)
	require.ErrorIs(t, l.Append(bad), ErrEvent)
	require.NoError(t, l.Close())
}

// TestPurgeLogPlace 空值、相对路径、不存在和符号链接都不是可用目录。
func TestPurgeLogPlace(t *testing.T) {
	dir := newDir(t)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(dir, link))
	for _, path := range []string{"", "journal", filepath.Join(dir, "none"), link} {
		_, err := Open(path)
		require.Error(t, err, path)
	}
}

// TestPurgeLogTorn 断电留下半条时停下，原文件不得被改动。
func TestPurgeLogTorn(t *testing.T) {
	dir := started(t)
	appendRaw(t, dir, `{"no":4,"kind":"EV`)
	before, err := os.ReadFile(journalPath(dir))
	require.NoError(t, err)
	_, err = reopen(t, dir)
	require.ErrorIs(t, err, ErrTorn)
	after, err := os.ReadFile(journalPath(dir))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

// appendRaw 模拟磁盘上多出的残缺字节。
func appendRaw(t *testing.T, dir, text string) {
	t.Helper()
	f, err := os.OpenFile(journalPath(dir), os.O_APPEND|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = f.WriteString(text)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// lines 读出全部行，保留换行。
func lines(t *testing.T, dir string) [][]byte {
	t.Helper()
	raw, err := os.ReadFile(journalPath(dir))
	require.NoError(t, err)
	out := bytes.SplitAfter(raw, []byte("\n"))
	return out[:len(out)-1]
}

// rewrite 用指定行覆盖记录文件。
func rewrite(t *testing.T, dir string, rows [][]byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(journalPath(dir), bytes.Join(rows, nil), 0600))
}

// TestPurgeLogGap 中间少一行时校验链断开。
func TestPurgeLogGap(t *testing.T) {
	dir := started(t)
	rows := lines(t, dir)
	require.Len(t, rows, 3)
	rewrite(t, dir, [][]byte{rows[0], rows[2]})
	_, err := reopen(t, dir)
	require.ErrorIs(t, err, ErrBroken)
}

// TestPurgeLogChanged 改一个数字、换行序或加未知字段都不能通过。
func TestPurgeLogChanged(t *testing.T) {
	for _, change := range []func([]byte) []byte{
		func(b []byte) []byte { return bytes.Replace(b, []byte(`"id":7`), []byte(`"id":8`), 1) },
		func(b []byte) []byte { return bytes.Replace(b, []byte(`{"no"`), []byte(`{ "no"`), 1) },
		func(b []byte) []byte { return bytes.Replace(b, []byte(`{"no"`), []byte(`{"x":1,"no"`), 1) },
	} {
		// 只改中间一行，首尾保持原样。
		dir := started(t)
		rows := lines(t, dir)
		next := change(rows[1])
		require.NotEqual(t, rows[1], next)
		rewrite(t, dir, [][]byte{rows[0], next, rows[2]})
		_, err := reopen(t, dir)
		require.ErrorIs(t, err, ErrBroken)
	}
}

// TestPurgeLogLost 从未启用、记录文件丢失和尾标丢失是三种不同情形，都不能自动新建。
func TestPurgeLogLost(t *testing.T) {
	_, err := reopen(t, newDir(t))
	require.ErrorIs(t, err, ErrAbsent)
	dir := started(t)
	require.NoError(t, os.Remove(journalPath(dir)))
	_, err = reopen(t, dir)
	require.ErrorIs(t, err, ErrLost)
	// 丢失后不能当成首次启用重建。
	s, err := Open(dir)
	require.NoError(t, err)
	_, err = s.Create(t.Context(), 1)
	require.ErrorIs(t, err, ErrLost)
	other := started(t)
	require.NoError(t, os.Remove(filepath.Join(other, "tenant-1.head")))
	_, err = reopen(t, other)
	require.ErrorIs(t, err, ErrLost)
}

// TestPurgeLogTail 尾部整行丢失时校验链仍然成立，由尾标识别。
func TestPurgeLogTail(t *testing.T) {
	dir := started(t)
	rows := lines(t, dir)
	rewrite(t, dir, rows[:2])
	_, err := reopen(t, dir)
	require.ErrorIs(t, err, ErrLost)
}

// TestPurgeLogHeadBehind 记录已落盘、尾标没来得及更新时可以继续，下次写入补齐。
func TestPurgeLogHeadBehind(t *testing.T) {
	dir := started(t)
	head := filepath.Join(dir, "tenant-1.head")
	old, err := os.ReadFile(head)
	require.NoError(t, err)
	l, err := reopen(t, dir)
	require.NoError(t, err)
	require.NoError(t, l.Append(sealed(8, 3)))
	require.NoError(t, l.Close())
	// 退回旧尾标，相当于两次落盘之间断电。
	require.NoError(t, os.WriteFile(head, old, 0600))
	l, err = reopen(t, dir)
	require.NoError(t, err)
	require.Len(t, l.Pending(), 1)
	require.NoError(t, l.Keep())
	require.EqualValues(t, 3, l.Water())
}

// TestPurgeLogVoid 回滚的事件留痕但不占水位，下一件接着用同一个号。
func TestPurgeLogVoid(t *testing.T) {
	dir := started(t)
	l, err := reopen(t, dir)
	require.NoError(t, err)
	require.NoError(t, l.Append(sealed(8, 3)))
	require.NoError(t, l.Append(sealed(9, 4)))
	require.NoError(t, l.Void())
	require.EqualValues(t, 2, l.Water())
	require.Len(t, l.Active(), 1)
	// 同一个水位号给下一件使用，不跳号。
	require.NoError(t, l.Append(sealed(9, 3)))
	require.NoError(t, l.Keep())
	require.NoError(t, l.Close())
	l, err = reopen(t, dir)
	require.NoError(t, err)
	require.Equal(t, []Event{sealed(7, 2), sealed(9, 3)}, l.Active())
	// 没有未定事件时不能再下结论。
	require.ErrorIs(t, l.Keep(), ErrEvent)
	require.ErrorIs(t, l.Void(), ErrEvent)
}

// TestPurgeLogUndo 恢复旧库后作废的事件仍占原水位，已作废的不能再次作废。
func TestPurgeLogUndo(t *testing.T) {
	dir := started(t)
	l, err := reopen(t, dir)
	require.NoError(t, err)
	require.ErrorIs(t, l.Undo([]int64{9}), ErrEvent)
	require.NoError(t, l.Undo([]int64{2}))
	require.ErrorIs(t, l.Undo([]int64{2}), ErrEvent)
	require.EqualValues(t, 2, l.Water())
	require.Empty(t, l.Active())
	require.NoError(t, l.Append(sealed(7, 3)))
}

// TestPurgeLogOneWriter 一方持有时另一方按时限退出，不读到未定内容。
func TestPurgeLogOneWriter(t *testing.T) {
	dir := started(t)
	l, err := reopen(t, dir)
	require.NoError(t, err)
	s, err := Open(dir)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = s.Lock(ctx, 1)
	require.ErrorIs(t, err, ErrBusy)
	// 其他企业各用自己的锁。
	_, err = s.Lock(t.Context(), 2)
	require.ErrorIs(t, err, ErrAbsent)
	require.NoError(t, l.Close())
	_, err = reopen(t, dir)
	require.NoError(t, err)
}

// TestPurgeLogRepair 只截去最后的半条并另存原字节，完整内容不变。
func TestPurgeLogRepair(t *testing.T) {
	dir := started(t)
	whole, err := os.ReadFile(journalPath(dir))
	require.NoError(t, err)
	s, err := Open(dir)
	require.NoError(t, err)
	// 没有残缺时不做任何事。
	kept, err := s.Repair(t.Context(), 1)
	require.NoError(t, err)
	require.Empty(t, kept)
	// 半条另存后截掉，完整部分一个字节不变。
	appendRaw(t, dir, `{"no":4`)
	kept, err = s.Repair(t.Context(), 1)
	require.NoError(t, err)
	torn, err := os.ReadFile(filepath.Join(dir, kept))
	require.NoError(t, err)
	require.Equal(t, `{"no":4`, string(torn))
	after, err := os.ReadFile(journalPath(dir))
	require.NoError(t, err)
	require.Equal(t, whole, after)
	_, err = reopen(t, dir)
	require.NoError(t, err)
}

// TestPurgeLogRepairRefuses 已落盘的行损坏时不能用截尾掩盖。
func TestPurgeLogRepairRefuses(t *testing.T) {
	dir := started(t)
	rows := lines(t, dir)
	// 第三行写成半条，尾标仍指向它，说明已确认的内容丢了。
	rewrite(t, dir, [][]byte{rows[0], rows[1], rows[2][:20]})
	s, err := Open(dir)
	require.NoError(t, err)
	_, err = s.Repair(t.Context(), 1)
	require.ErrorIs(t, err, ErrLost)
	rewrite(t, dir, [][]byte{rows[0], bytes.Replace(rows[1], []byte(`"id":7`), []byte(`"id":8`), 1), rows[2], []byte(`{"n`)})
	_, err = s.Repair(t.Context(), 1)
	require.ErrorIs(t, err, ErrBroken)
}

// TestPurgeLogCreateOnce 首次启用只能一次，落盘一半的启用可以补完。
func TestPurgeLogCreateOnce(t *testing.T) {
	dir := newDir(t)
	s, err := Open(dir)
	require.NoError(t, err)
	l, err := s.Create(t.Context(), 1)
	require.NoError(t, err)
	mark := l.Mark()
	require.NoError(t, l.Close())
	_, err = s.Create(t.Context(), 1)
	require.ErrorIs(t, err, ErrExists)
	// 只差尾标时沿用原编号补完，不另发编号。
	require.NoError(t, os.Remove(filepath.Join(dir, "tenant-1.head")))
	l, err = s.Create(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, mark, l.Mark())
	require.NoError(t, l.Close())
}

// TestPurgeLogWriteFailure 写入失败不得留下可被当作成功的内容。
func TestPurgeLogWriteFailure(t *testing.T) {
	dir := started(t)
	l, err := reopen(t, dir)
	require.NoError(t, err)
	// 提前关闭描述符，模拟落盘失败。
	require.NoError(t, l.file.Close())
	err = l.Append(sealed(8, 3))
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrEvent))
	require.Error(t, l.Keep())
	require.EqualValues(t, 2, l.Water())
	require.NotContains(t, strings.ToLower(err.Error()), dir)
}

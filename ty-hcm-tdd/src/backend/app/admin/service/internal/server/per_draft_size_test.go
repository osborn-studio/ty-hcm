// 大小边界使用带合规私有辅助块的真实 PNG，经独立文件路由传输。
package server_test

import (
	"encoding/binary"
	"hash/crc32"
	"net/http/httptest"
	"testing"
)

// fullDraftImage 在 IEND 前添加不影响像素的非关键块，保留合法的块长度和校验值。
func fullDraftImage(t *testing.T) []byte {
	t.Helper()
	small := draftImage(t)
	raw := make([]byte, 20<<20)
	start := copy(raw, small[:len(small)-12])
	end := len(raw) - 12
	chunk := raw[start:end]
	binary.BigEndian.PutUint32(chunk, uint32(len(chunk)-12))
	copy(chunk[4:], "prIv")
	binary.BigEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[4:len(chunk)-4]))
	copy(raw[end:], small[len(small)-12:])
	return raw
}

// TestPERDraftFileLimit 传输编码开销不能挤占原件的二十兆上限。
func TestPERDraftFileLimit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	m := draftPermissions(t, false, "upload")
	srv := httptest.NewServer(m.http)
	defer srv.Close()
	saved := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	raw := fullDraftImage(t)
	code, _ := draftPost(srv, m.reader.token, "upload", draftFile(saved, append(raw, 1)))
	if code != 400 && code != 413 {
		t.Fatal("超限一字节应拒绝", code)
	}
	verifyFileCount(t, m, dir, 0)
	// 恰好二十兆上传并核对物理对象数量。
	code, out := draftPost(srv, m.reader.token, "upload", draftFile(saved, raw))
	if code != 200 || out["version"] != "2" {
		t.Fatal("上限内有效文件未关联", code)
	}
	verifyFileCount(t, m, dir, 1)
}

// TestPERDraftFileFailure 无效文件及旧版本写入失败，不得遗留待提交对象。
func TestPERDraftFileFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	m := draftPermissions(t, false, "upload")
	saved := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	raw := draftImage(t)
	q := draftFile(saved, raw)
	q["fileName"] = "非实际后缀.pdf"
	m.reader.call(t, draftPath+"upload", q, 400)
	// 用户补改了字段，原窗口上传必须重新核对版本。
	m.reader.call(t, draftPath+"save", draftSave(saved, "staffNo", "0007"), 200)
	m.reader.call(t, draftPath+"upload", draftFile(saved, raw), 409)
	verifyFileCount(t, m, dir, 0)
}

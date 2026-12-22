// 使用真实登录与受控文件夹上传并取回合成原件。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// draftImage 合成可解码的图片，原始内容超过普通消息体限制。
func draftImage(t *testing.T) []byte {
	t.Helper()
	sample := image.NewRGBA(image.Rect(0, 0, 220, 200))
	_, err := rand.Read(sample.Pix)
	ensure(t, err)
	var b bytes.Buffer
	ensure(t, png.Encode(&b, sample))
	if b.Len() <= 65536 {
		t.Fatal("样本未超普通请求限制")
	}
	return b.Bytes()
}

// draftFile 入职单来源和旧版与受控字节一起送达。
func draftFile(saved object, raw []byte) object {
	q := draftTarget(saved)
	q["requestId"] = rand.Text()
	return object{"target": q, "fileName": "合成材料.png", "content": base64.StdEncoding.EncodeToString(raw)}
}

// TestPERDraftMaterialTransfer 登录后上传超过普通限制的原件，下载须逐字节一致。
func TestPERDraftMaterialTransfer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	m := draftPermissions(t, false, "upload", "download")
	saved := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	raw := draftImage(t)
	q := draftFile(saved, raw)
	out := m.reader.call(t, draftPath+"upload", q, 200)
	if out["version"] != "2" || out["materials"] == nil {
		t.Fatal("原件未绑定到新版本")
	}
	// 重放不能增加临时对象或数据库记录。
	m.reader.call(t, draftPath+"upload", q, 200)
	verifyFileCount(t, m, dir, 1)
	verifyMaterialDownload(t, m.reader, out, raw)
}

// verifyFileCount 同时核对底座文件、修订引用和物理文件。
func verifyFileCount(t *testing.T, m *matchEnv, dir string, want int) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	files, err := os.ReadDir(dir)
	ensure(t, err)
	if len(files) != want || m.db.Client.File.Query().CountX(ctx) != want || m.db.Client.HcmFileRef.Query().CountX(ctx) != want {
		t.Fatal("原件和受理记录数量不一致")
	}
}

// verifyMaterialDownload 回读原件与拒绝伪造版本。
func verifyMaterialDownload(t *testing.T, f *fixture, got object, raw []byte) {
	t.Helper()
	ref := got["materials"].([]any)[0].(object)
	q := object{"target": draftTarget(got), "material": ref}
	file := f.call(t, draftPath+"download", q, 200)
	data, err := base64.StdEncoding.DecodeString(file["content"].(string))
	ensure(t, err)
	if file["mediaType"] != "image/png" || !bytes.Equal(data, raw) {
		t.Fatal("下载图片不一致")
	}
	ref["fileVersion"] = "foreign"
	f.call(t, draftPath+"download", q, 404)
}

// TestPERDraftMaterialRights 只有入职经办权不能上传原件或查询他人的文件名。
func TestPERDraftMaterialRights(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	m := draftEnv(t)
	got := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	q := draftFile(got, draftImage(t))
	m.reader.call(t, draftPath+"upload", q, 403)
	fake := object{"fileId": "1", "digest": "fake", "fileVersion": "1", "extension": "png"}
	m.reader.call(t, draftPath+"download", object{"target": draftTarget(got), "material": fake}, 403)
	verifyFileCount(t, m, dir, 0)
}

// TestPERDraftOrdinaryLimit 普通表单入口仍只能传入最多六十四千字节。
func TestPERDraftOrdinaryLimit(t *testing.T) {
	m := draftEnv(t)
	q := draftCreate()
	q["data"] = object{"note": string(bytes.Repeat([]byte("x"), 65537))}
	q["updateMask"] = "note"
	got := m.reader.call(t, draftPath+"create", q, 400)
	if got["reason"] != "CODEC" {
		t.Fatal("超限普通请求到达业务层")
	}
}

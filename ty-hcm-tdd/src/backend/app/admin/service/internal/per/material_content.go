// 受控材料核对扩展名与实际字节，拒绝路径、截断及像素数超限的图片。
package per

import (
	"bytes"
	"image"
	_ "image/jpeg" // 注册 JPEG 解码器。
	_ "image/png"  // 注册 PNG 解码器。
	"path/filepath"
	"strings"
	"unicode"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// MaterialLimit 按原始字节限制单件材料。
const MaterialLimit = 20 << 20

// CheckMaterial 只返回受控扩展名，不保留用户提交的文件名。
func CheckMaterial(name string, raw []byte) (string, error) {
	if len(raw) == 0 || len(raw) > MaterialLimit || len(name) > 255 || strings.ContainsAny(name, "/\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", orgfacts.ErrInvalid
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if len(name) <= len(ext)+1 || strings.TrimSpace(name) != name {
		return "", orgfacts.ErrInvalid
	}
	if ext == "pdf" && materialPDF(raw) {
		return ext, nil
	}
	// 两种 JPEG 后缀统一为同一受控扩展名。
	if ext == "jpg" {
		ext = "jpeg"
	}
	if (ext == "png" || ext == "jpeg") && materialImage(raw, ext) {
		return ext, nil
	}
	return "", orgfacts.ErrInvalid
}

// materialImage 先检查像素上限，随后实际解码，只有头部的图片不能通过。
func materialImage(raw []byte, want string) bool {
	c, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || kind != want || c.Width < 1 || c.Height < 1 || c.Width > 25000000/c.Height {
		return false
	}
	reader := bytes.NewReader(raw)
	_, format, err := image.Decode(reader)
	return err == nil && format == want && reader.Len() == 0
}

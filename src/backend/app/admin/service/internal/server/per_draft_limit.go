// 限额只在精确的原件上传路由放宽。其他入口一律保留 64 KiB 限制。
package server

import (
	"encoding/base64"
	"go-wind-admin/app/admin/service/internal/per"
	"net/http"
)

// limitPersonnelBody 文件原始上限独立于 JSON 传输开销，业务层还须校验解码长度。
func limitPersonnelBody(w http.ResponseWriter, r *http.Request) bool {
	limit := 65536
	// 资料更正证明与入职材料共用同一原件上限，避免大图在解码前被截断。
	if r.Method == "POST" && r.URL.Path == "/admin/v1/enterprise-personnel-profile/identity" && r.URL.RawQuery == "" {
		limit = base64.StdEncoding.EncodedLen(per.MaterialLimit) + 4096
	}
	if r.Method == "POST" && r.URL.Path == "/admin/v1/enterprise-personnel/drafts/upload" && r.URL.RawQuery == "" {
		limit = base64.StdEncoding.EncodedLen(per.MaterialLimit) + 4096
		// 已知超限时在解析正文前拒绝。
		if r.ContentLength > int64(limit) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"code":413,"reason":"PER_FILE_TOO_LARGE"}`))
			return false
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, int64(limit))
	return true
}

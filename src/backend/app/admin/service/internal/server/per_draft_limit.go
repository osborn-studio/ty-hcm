// 限额只在精确的原件上传路由放宽。其他入口一律保留 64 KiB 限制。
package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/per"
	"io"
	"net/http"
)

// limitPersonnelBody 文件原始上限独立于 JSON 传输开销，业务层还须校验解码长度。
func limitPersonnelBody(w http.ResponseWriter, r *http.Request) bool {
	limit := 65536
	if largeNameRequest(r) {
		return limitNameDocument(w, r)
	}
	// 资料更正证明与入职材料共用同一原件上限，避免大图在解码前被截断。
	if r.Method == "POST" && r.URL.Path == "/admin/v1/enterprise-personnel-profile/identity" && r.URL.RawQuery == "" {
		limit = 2*base64.StdEncoding.EncodedLen(per.MaterialLimit) + 4096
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

// largeNameRequest 可能含证件的预览和确认才检查额外图片，普通请求仍按原限额。
func largeNameRequest(r *http.Request) bool {
	const path = "/admin/v1/enterprise-personnel/approvals/"
	return r.Method == "POST" && r.URL.RawQuery == "" && (r.ContentLength < 0 || r.ContentLength > 65536) && (r.URL.Path == path+"preview" || r.URL.Path == path+"change")
}

// limitNameDocument 只允许退补命令扣除新证件的编码体积，其他审批请求不增加额度。
func limitNameDocument(w http.ResponseWriter, r *http.Request) bool {
	maxSize := base64.StdEncoding.EncodedLen(per.MaterialLimit) + 65536
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(maxSize)))
	if err != nil || len(body) > 65536 && !nameDocumentEnvelope(body) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = w.Write([]byte(`{"code":413,"reason":"PER_FILE_TOO_LARGE"}`))
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}

// nameDocumentEnvelope 传输大小只认可本人证件图片字段，业务层再逐项检查格式及权限。
func nameDocumentEnvelope(body []byte) bool {
	var in struct {
		Action    string
		Document  struct{ Content json.RawMessage } `json:"nameDocument"`
		Alternate struct{ Content json.RawMessage } `json:"name_document"`
	}
	if json.Unmarshal(body, &in) != nil || in.Action != "REDISPATCH" {
		return false
	}
	size := max(len(in.Document.Content), len(in.Alternate.Content))
	return size > 2 && len(body)-size+2 <= 65536
}

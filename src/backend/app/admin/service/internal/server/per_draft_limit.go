// 限额只在精确的原件上传路由放宽。其他入口一律保留 64 KiB 限制。
package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"io"
	"net/http"
)

const (
	// plainBody 普通请求的正文上限。
	plainBody = 65536
	// materialRoute 上传入职材料，一次一张照片。
	materialRoute = "/admin/v1/enterprise-personnel/drafts/upload"
)

// bodyCap 这个请求的正文最多收多少字节，只有精确的照片地址才放宽。收请求的时限也按它区分。
func bodyCap(r *http.Request) int {
	photo := base64.StdEncoding.EncodedLen(per.MaterialLimit)
	exact := r.Method == "POST" && r.URL.RawQuery == ""
	switch {
	case largeNameRequest(r):
		return photo + plainBody
	// 资料更正证明与入职材料共用同一原件上限，避免大图在解码前被截断。
	case exact && r.URL.Path == "/admin/v1/enterprise-personnel-profile/identity":
		return 2*photo + 4096
	case exact && r.URL.Path == materialRoute:
		return photo + 4096
	case rosterRequest(r):
		return base64.StdEncoding.EncodedLen(perfile.MaxFile) + 4096
	}
	return plainBody
}

// rosterRequest 在职名单的检查和提交一次发来整本工作簿，核对和翻页都不带文件。
func rosterRequest(r *http.Request) bool {
	const path = "/admin/v1/enterprise-personnel-opening/"
	return r.Method == "POST" && r.URL.RawQuery == "" && (r.URL.Path == path+"preview" || r.URL.Path == path+"submit")
}

// limitPersonnelBody 文件原始上限独立于 JSON 传输开销，业务层还须校验解码长度。
func limitPersonnelBody(w http.ResponseWriter, r *http.Request) bool {
	if largeNameRequest(r) {
		return limitNameDocument(w, r)
	}
	size := bodyCap(r)
	// 已知超限时在解析正文前拒绝。
	if (r.URL.Path == materialRoute || rosterRequest(r)) && size > plainBody && r.ContentLength > int64(size) {
		rejectLarge(w)
		return false
	}
	return receiveBody(w, r, size)
}

// rejectLarge 沿用原来的超限答复。
func rejectLarge(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	_, _ = w.Write([]byte(`{"code":413,"reason":"PER_FILE_TOO_LARGE"}`))
}

// largeNameRequest 可能含证件的预览和确认才检查额外图片，普通请求仍按原限额。
func largeNameRequest(r *http.Request) bool {
	const path = "/admin/v1/enterprise-personnel/approvals/"
	return r.Method == "POST" && r.URL.RawQuery == "" && (r.ContentLength < 0 || r.ContentLength > plainBody) && (r.URL.Path == path+"preview" || r.URL.Path == path+"change")
}

// limitNameDocument 只允许退补命令扣除新证件的编码体积，其他审批请求不增加额度。
func limitNameDocument(w http.ResponseWriter, r *http.Request) bool {
	if !receiveBody(w, r, bodyCap(r)) {
		return false
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || len(body) > plainBody && !nameDocumentEnvelope(body) {
		rejectLarge(w)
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
	return size > 2 && len(body)-size+2 <= plainBody
}

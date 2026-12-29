// 草稿冲突通过统一的 Kratos 响应编码返回当前授权正文，不写错误详情。
package server

import (
	"encoding/json"
	stdhttp "net/http"

	"github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// encodePageDraft 省略无权和未填字段，冲突提示与最新正文同一版本。
func encodePageDraft(w stdhttp.ResponseWriter, r *stdhttp.Request, draft *api.EntryPageDraftReply) error {
	raw, err := protojson.Marshal(draft)
	if err != nil {
		return err
	}
	// 统一错误跟踪仍由人事外层过滤器处理。
	if draft.Message != "" {
		w.WriteHeader(stdhttp.StatusConflict)
	}
	return http.DefaultResponseEncoder(w, r, json.RawMessage(raw))
}

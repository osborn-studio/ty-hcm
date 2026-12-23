// 工资分段预览复用名册入口的限流、严格正文核对和错误隔离，不生成工资，也不写入业务数据；预览额度的
// 频率限制和重试提示见 personnel_export_limit.go。
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	// 请求体只用于核对显式零值，正文合法性沿用目录的重复键核对。
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// PersonnelPayrollPreview 返回一页获权的月内片，不生成工资，也不写入任何业务数据；预览额度用尽时按频率限制返回并带重试提示。
func (s *Platform) PersonnelPayrollPreview(ctx context.Context, in *api.PersonnelPayrollQuery) (*api.PersonnelPayrollReply, error) {
	// 入口只记录受控业务名，不记录条件、快照凭据或账号。
	log.Print("【员工与任职-工资预览】请求={}")
	payrollDefaults(ctx)
	out, wait, err := payrollCall(ctx, s, in)
	// 只有预览额度用尽才带剩余等待时长，其余错误保持原有状态和类别。
	if wait > 0 {
		personnelRetryAfter(ctx, wait)
	}
	return out, err
}

// payrollDefaults 把显式的零值页码和页大小按省略处理：ProtoJSON 省略默认值，名册的严格正文核对
// 会把二者视为不一致。其余正文保持原样，未知键、别名、空值和查询串仍由 rosterCall 拒绝。
func payrollDefaults(ctx context.Context) {
	r, ok := khttp.RequestFromServerContext(ctx)
	if !ok || r.Body == nil {
		return
	}
	// 读出的正文先原样放回，读取失败或缺正文时留给严格核对拒绝。
	raw, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	// 只规范化通过重复键核对的 JSON 对象，其余正文保持原样。
	var body map[string]json.RawMessage
	if err != nil || !scopecatalog.ValidDocument(raw) || json.Unmarshal(raw, &body) != nil {
		return
	}
	// 只有确实出现零值键时才改写正文。
	if out, ok := payrollWithoutZero(body); ok {
		r.Body = io.NopCloser(bytes.NewReader(out))
	}
}

// payrollWithoutZero 去掉数值为零的页码和页大小键；没有零值键时不改写正文。
func payrollWithoutZero(body map[string]json.RawMessage) ([]byte, bool) {
	changed := false
	// 只有数值零与省略等价，其他取值一律保持原样。
	for _, key := range []string{"page", "size"} {
		if value, ok := body[key]; ok && bytes.Equal(value, []byte("0")) {
			delete(body, key)
			changed = true
		}
	}
	if !changed {
		return nil, false
	}
	out, err := json.Marshal(body)
	return out, err == nil
}

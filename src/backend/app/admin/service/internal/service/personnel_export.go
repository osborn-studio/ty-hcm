// 人员导出装配复用名册的认证、严格正文核对和受控错误转换。
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"google.golang.org/protobuf/proto"

	// 导出协议、名册目录和字段目录提供消息约束、鉴权及正文校验。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// CreatePersonnelExport 校验当前会话和原预览请求后进入异步批次受理入口。
func (s *Platform) CreatePersonnelExport(ctx context.Context, in *api.PersonnelExportRequest) (*api.PersonnelExportReply, error) {
	exportDefaults(ctx)
	return exportCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelExportReply, error) {
		return a.ExportCreate(ctx, in)
	})
}

// PersonnelExportProgress 按原受理号重新校验当前会话后查询进度。
func (s *Platform) PersonnelExportProgress(ctx context.Context, in *api.PersonnelExportQuery) (*api.PersonnelExportReply, error) {
	return exportCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelExportReply, error) {
		return a.ExportProgress(ctx, in)
	})
}

// DownloadPersonnelExport 重新校验当前会话和原批次凭证后进入下载入口。
func (s *Platform) DownloadPersonnelExport(ctx context.Context, in *api.PersonnelExportDownloadRequest) (*api.PersonnelImportFileReply, error) {
	return exportCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelImportFileReply, error) {
		return a.ExportDownload(ctx, in)
	})
}

// exportCall 沿用服务统一禁缓存响应，并在名册错误转换前识别文件限流。
func exportCall[T any](ctx context.Context, s *Platform, in proto.Message, run func(directory.SelfAccess) (*T, error)) (*T, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*T, error) {
		out, err := run(a.WithDaily(s.dailyVault(a)))
		return out, exportError(ctx, err)
	})
}

// exportError 把文件频率限制转换为名册入口可识别的限流错误。
func exportError(ctx context.Context, err error) error {
	if wait, limited := directory.ExportWait(err); limited {
		personnelRetryAfter(ctx, wait)
		return errPERBusy
	}
	if !errors.Is(err, directory.ErrImportLimit) {
		return err
	}
	// 文件限流复用一分钟窗口的 Retry-After 应答头。
	personnelRetryAfter(ctx, time.Minute)
	return errPERBusy
}

// exportDefaults 仅兼容嵌套名册和工资查询中显式为零的页码与页大小。
func exportDefaults(ctx context.Context) {
	r, ok := khttp.RequestFromServerContext(ctx)
	if !ok || r.Body == nil {
		return
	}
	// 读取后先恢复原文，非法正文继续由严格核对拒绝。
	raw, err := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var body map[string]json.RawMessage
	if err != nil || !scopecatalog.ValidDocument(raw) || json.Unmarshal(raw, &body) != nil {
		return
	}
	// 只有实际删除零值键时才替换正文。
	if out, ok := exportWithoutZero(body); ok {
		r.Body = io.NopCloser(bytes.NewReader(out))
	}
}

// exportWithoutZero 分别处理两种嵌套查询，保留所有其他键和原始类型。
func exportWithoutZero(body map[string]json.RawMessage) ([]byte, bool) {
	changed := false
	for _, key := range []string{"payroll", "roster"} {
		nested, ok := exportNestedWithoutZero(body[key])
		if !ok {
			continue
		}
		body[key] = nested
		changed = true
	}
	if !changed {
		return nil, false
	}
	// 仅在嵌套正文实际变化时生成替换内容。
	out, err := json.Marshal(body)
	return out, err == nil
}

// exportNestedWithoutZero 复用工资预览的零值规则，非对象正文保持不变。
func exportNestedWithoutZero(raw json.RawMessage) (json.RawMessage, bool) {
	var body map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &body) != nil {
		return nil, false
	}
	out, ok := payrollWithoutZero(body)
	return out, ok
}

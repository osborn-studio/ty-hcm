package server

import (
	"context"
	"net/url"
	"strconv"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport/http"

	"go-wind-admin/app/admin/service/internal/service"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
)

// OperationRptReportServiceDownload 报告 PDF 下载操作名。
// 不加入 JWT 白名单:走 JWT + RBAC 保护(report:list 权限,PRD §3.1);预览复用本路由(RPT-R24)。
const OperationRptReportServiceDownload = "/screening.service.v1.RptReportService/Download"

// registerRptReportDownloadHandler 注册报告 PDF 下载文件流路由。
// 文件流无法使用代码生成的 Handler,参照 device_upload_handler 手动注册(计划 805779 任务 0006)。
func registerRptReportDownloadHandler(srv *http.Server, svc *service.RptReportService) {
	r := srv.Route("/")
	r.GET("admin/v1/reports/{report_id}/download", _RptReportService_Download_HTTP_Handler(svc))
}

// _RptReportService_Download_HTTP_Handler 报告 PDF 文件流处理器。
func _RptReportService_Download_HTTP_Handler(svc *service.RptReportService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, OperationRptReportServiceDownload)

		// 绑定路径参数 {report_id}
		var in screeningV1.DownloadRptReportRequest
		if err := ctx.BindVars(&in); err != nil {
			return errors.BadRequest("INVALID_PARAM", "路径参数错误")
		}

		// 走中间件链调用业务方法(JWT+RBAC 与审计日志生效,下载/预览统一审计为文件获取)
		h := ctx.Middleware(func(c context.Context, req interface{}) (interface{}, error) {
			return svc.Download(c, req.(*screeningV1.DownloadRptReportRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		reply := out.(*screeningV1.DownloadRptReportResponse)

		// 以附件流返回 PDF(RPT-R25:RFC5987 中文文件名;前端预览走 blob 渲染不受 disposition 影响)
		rw := ctx.Response()
		rw.Header().Set("Content-Type", reply.GetMime())
		rw.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(reply.GetFileName()))
		rw.Header().Set("Content-Length", strconv.Itoa(len(reply.GetFile())))
		rw.WriteHeader(200)
		_, err = rw.Write(reply.GetFile())
		return err
	}
}

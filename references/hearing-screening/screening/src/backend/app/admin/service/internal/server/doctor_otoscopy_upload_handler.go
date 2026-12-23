package server

import (
	"context"
	"io"
	stdhttp "net/http"
	"net/url"
	"strconv"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport/http"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/service"
)

// OperationDoctorUploadOtoscopyReport 耳镜 PDF 上传操作名。
// 不加入 JWT 白名单：走 JWT + RBAC 保护（医生端登录后调用）。
const OperationDoctorUploadOtoscopyReport = "/admin.service.v1.DoctorService/UploadOtoscopyReport"

// OperationDoctorDownloadOtoscopyReport 耳镜 PDF 下载操作名（附件流，同样走 JWT + RBAC）。
const OperationDoctorDownloadOtoscopyReport = "/admin.service.v1.DoctorService/DownloadOtoscopyReport"

// registerDoctorOtoscopyUploadHandler 注册耳镜 PDF 上传路由（计划 203834 任务 0007）。
// multipart 上传无法使用代码生成的 Handler（file 字段不能走 JSON body），
// 参照 device_upload_handler.go 既有范式手动注册；该路由覆盖生成器为同一路径注册的 JSON handler。
func registerDoctorOtoscopyUploadHandler(srv *http.Server, svc *service.DoctorService) {
	r := srv.Route("/")
	r.POST("admin/v1/doctor/subjects/{subject_id}/otoscopy-reports", _Doctor_UploadOtoscopyReport_HTTP_Handler(svc))
	r.GET("admin/v1/doctor/otoscopy-reports/{id}/download", _Doctor_DownloadOtoscopyReport_HTTP_Handler(svc))
}

// _Doctor_UploadOtoscopyReport_HTTP_Handler 耳镜 PDF multipart 处理器。
func _Doctor_UploadOtoscopyReport_HTTP_Handler(svc *service.DoctorService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, OperationDoctorUploadOtoscopyReport)

		// 请求体上限：10MB 文件 + multipart 组包余量，防超大 body 打爆内存
		ctx.Request().Body = stdhttp.MaxBytesReader(nil, ctx.Request().Body, 12<<20)

		in, err := bindOtoscopyUploadRequest(ctx)
		if err != nil {
			return err
		}
		// 走中间件链调用业务方法（JWT/RBAC/审计等横切逻辑生效）
		h := ctx.Middleware(func(c context.Context, req any) (any, error) {
			uploadReq := req.(*screeningV1.UploadOtoscopyReportRequest)
			return withSanitizedUploadPayload(&uploadReq.File, func() (*screeningV1.UploadOtoscopyReportResponse, error) {
				return svc.UploadOtoscopyReport(c, uploadReq)
			})
		})
		out, err := h(ctx, in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*screeningV1.UploadOtoscopyReportResponse))
	}
}

// bindOtoscopyUploadRequest 解析路径参数与 multipart 表单，组装业务请求。
func bindOtoscopyUploadRequest(ctx http.Context) (*screeningV1.UploadOtoscopyReportRequest, error) {
	// 路径参数 {subject_id}
	subjectID, err := strconv.ParseUint(ctx.Vars().Get("subject_id"), 10, 32)
	if err != nil || subjectID == 0 {
		return nil, errors.BadRequest("INVALID_PARAM", "受试记录ID无效")
	}
	// 表单文件字段（含 MaxBytesReader 超限触发的解析失败）
	file, header, err := ctx.Request().FormFile("file")
	if err != nil {
		return nil, errors.BadRequest("INVALID_FILE", "缺少 file 表单字段或请求体超限")
	}
	defer file.Close()
	fileData, err := io.ReadAll(file)
	if err != nil {
		return nil, errors.BadRequest("INVALID_FILE", "读取上传文件失败")
	}
	// 文件名优先取表单声明，缺省回退 multipart 文件头
	fileName := ctx.Request().FormValue("fileName")
	if fileName == "" {
		fileName = header.Filename
	}
	return &screeningV1.UploadOtoscopyReportRequest{
		SubjectId: uint32(subjectID),
		File:      fileData,
		FileName:  fileName,
	}, nil
}

// _Doctor_DownloadOtoscopyReport_HTTP_Handler 耳镜 PDF 附件流下载处理器。
func _Doctor_DownloadOtoscopyReport_HTTP_Handler(svc *service.DoctorService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, OperationDoctorDownloadOtoscopyReport)

		// 绑定路径参数 {id}
		var in screeningV1.DownloadOtoscopyReportRequest
		if err := ctx.BindVars(&in); err != nil {
			return errors.BadRequest("INVALID_PARAM", "路径参数错误")
		}
		// 走中间件链调用业务方法（JWT/RBAC/审计生效）
		h := ctx.Middleware(func(c context.Context, req any) (any, error) {
			return svc.DownloadOtoscopyReport(c, req.(*screeningV1.DownloadOtoscopyReportRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return writeOtoscopyAttachment(ctx, out.(*screeningV1.DownloadOtoscopyReportResponse))
	}
}

// writeOtoscopyAttachment 以附件流写回 PDF（文件名含中文/空格，用 RFC5987 编码）。
func writeOtoscopyAttachment(ctx http.Context, reply *screeningV1.DownloadOtoscopyReportResponse) error {
	rw := ctx.Response()
	rw.Header().Set("Content-Type", "application/pdf")
	rw.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(reply.GetFileName()))
	rw.Header().Set("Content-Length", strconv.Itoa(len(reply.GetFile())))
	rw.WriteHeader(200)
	_, err := rw.Write(reply.GetFile())
	return err
}

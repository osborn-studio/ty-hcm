package server

import (
	"context"
	"io"
	stdhttp "net/http"
	"net/url"
	"strconv"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport/http"

	"go-wind-admin/app/admin/service/internal/service"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
)

// OperationDeviceFileServiceUpload 设备文件上传操作名（加入 JWT 白名单，鉴权走 API Key）
const OperationDeviceFileServiceUpload = "/screening.service.v1.DeviceFileService/Upload"

// OperationDeviceFileServiceDownload 原始文件下载操作名。
// 不加入 JWT 白名单：走 JWT + RBAC 保护，仅主办方可用（DEV-05 权限）。
const OperationDeviceFileServiceDownload = "/screening.service.v1.DeviceFileService/Download"

// registerDeviceUploadHandler 注册设备文件上传与原始文件下载路由。
// multipart 上传与文件流下载无法使用代码生成的 Handler，参照 i_file_transfer_http.pb.go 手动注册。
func registerDeviceUploadHandler(srv *http.Server, svc *service.DeviceFileService) {
	r := srv.Route("/")
	r.POST("device/v1/files/upload", _DeviceFileService_Upload_HTTP_Handler(svc))
	r.GET("admin/v1/device-files/{id}/download", _DeviceFileService_Download_HTTP_Handler(svc))
}

// _DeviceFileService_Upload_HTTP_Handler 设备上传 multipart 处理器
func _DeviceFileService_Upload_HTTP_Handler(svc *service.DeviceFileService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, OperationDeviceFileServiceUpload)

		// 设备鉴权：API Key → 设备名（以 Key 归属为准，不信任表单声明）
		deviceName, ok := svc.VerifyAPIKey(ctx.Request().Header.Get("X-Device-Api-Key"))
		if !ok {
			return errors.Unauthorized("DEVICE_UNAUTHORIZED", "设备 API Key 无效")
		}

		// 请求体上限：50MB 文件 + multipart 组包余量，防超大 body 打爆内存
		ctx.Request().Body = stdhttp.MaxBytesReader(nil, ctx.Request().Body, 52<<20)

		// 解析 multipart 表单字段
		var in screeningV1.UploadDeviceFileRequest
		file, header, err := ctx.Request().FormFile("file")
		if err != nil {
			// 含 MaxBytesReader 超限触发的解析失败
			return errors.BadRequest("INVALID_FILE", "缺少 file 表单字段或请求体超限")
		}
		defer file.Close()
		fileData, err := io.ReadAll(file)
		if err != nil {
			return errors.BadRequest("INVALID_FILE", "读取上传文件失败")
		}
		in.File = fileData
		in.DeviceName = deviceName
		in.FileHash = ctx.Request().FormValue("fileHash")
		in.FileModifiedAt = ctx.Request().FormValue("fileModifiedAt")
		// 文件名优先取表单声明，缺省回退 multipart 文件头
		if v := ctx.Request().FormValue("fileName"); v != "" {
			in.FileName = v
		} else {
			in.FileName = header.Filename
		}

		// 走中间件链调用业务方法（审计日志等横切逻辑生效）
		h := ctx.Middleware(func(c context.Context, req interface{}) (interface{}, error) {
			uploadReq := req.(*screeningV1.UploadDeviceFileRequest)
			return withSanitizedUploadPayload(&uploadReq.File, func() (*screeningV1.UploadDeviceFileResponse, error) {
				return svc.Upload(c, uploadReq)
			})
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		return ctx.Result(200, out.(*screeningV1.UploadDeviceFileResponse))
	}
}

// _DeviceFileService_Download_HTTP_Handler 原始文件下载处理器（附件流）
func _DeviceFileService_Download_HTTP_Handler(svc *service.DeviceFileService) func(ctx http.Context) error {
	return func(ctx http.Context) error {
		http.SetOperation(ctx, OperationDeviceFileServiceDownload)

		// 绑定路径参数 {id}
		var in screeningV1.DownloadDeviceFileRequest
		if err := ctx.BindVars(&in); err != nil {
			return errors.BadRequest("INVALID_PARAM", "路径参数错误")
		}

		// 走中间件链调用业务方法（JWT+RBAC 与审计日志生效）
		h := ctx.Middleware(func(c context.Context, req interface{}) (interface{}, error) {
			return svc.Download(c, req.(*screeningV1.DownloadDeviceFileRequest))
		})
		out, err := h(ctx, &in)
		if err != nil {
			return err
		}
		reply := out.(*screeningV1.DownloadDeviceFileResponse)

		// 以附件流返回原始字节（DEV-05：与上传原件逐字节一致；文件名含中文/空格，用 RFC5987 编码）
		rw := ctx.Response()
		rw.Header().Set("Content-Type", reply.GetMime())
		rw.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(reply.GetFileName()))
		rw.Header().Set("Content-Length", strconv.Itoa(len(reply.GetFile())))
		rw.WriteHeader(200)
		_, err = rw.Write(reply.GetFile())
		return err
	}
}

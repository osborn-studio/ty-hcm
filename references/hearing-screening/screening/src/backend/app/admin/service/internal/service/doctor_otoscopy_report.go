package service

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/middleware/auth"
)

// 耳镜 PDF 报告存档（计划 203834 任务 0007）。
// 医生端上传耳镜检查 PDF 原件，报告生成时取最新一份追加到 PDF 末尾（任务 0008）。

const (
	// otoscopyPDFMaxSize 单份耳镜 PDF 上限 10MB，与报告成品上限 rptReportMaxSize 对齐
	otoscopyPDFMaxSize = 10 << 20
	// otoscopyBucket 耳镜 PDF 归属桶（复用报告同桶，按前缀区分）
	otoscopyBucket = "images"
)

// pdfMagic PDF 文件魔数：合法 PDF 必以 %PDF- 开头（不信任扩展名与前端声明的 MIME）
var pdfMagic = []byte("%PDF-")

// UploadOtoscopyReport 上传耳镜 PDF 报告（由 multipart 路由填充 req.File 后调用）。
func (s *DoctorService) UploadOtoscopyReport(ctx context.Context, req *screeningV1.UploadOtoscopyReportRequest) (*screeningV1.UploadOtoscopyReportResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-耳镜报告上传】subjectId=%d fileName=%s size=%d",
		req.GetSubjectId(), req.GetFileName(), len(req.GetFile()))
	// 入参与文件校验（格式/大小）
	if err := validateOtoscopyUpload(req); err != nil {
		return nil, err
	}
	// 受试记录存在性 + 租户可见性（TenantPrivacy 自动注入，跨租户查不到）
	subject, err := s.subjectRepo.GetEntityAdmin(ctx, req.GetSubjectId())
	if err != nil {
		return nil, err
	}
	if subject == nil {
		return nil, adminV1.ErrorNotFound("受试记录不存在")
	}
	return s.persistOtoscopyReport(ctx, req, subject)
}

// validateOtoscopyUpload 上传入参校验：subjectId / 文件非空 / PDF 魔数 / 体积上限。
func validateOtoscopyUpload(req *screeningV1.UploadOtoscopyReportRequest) error {
	if req == nil || req.GetSubjectId() == 0 {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	file := req.GetFile()
	if len(file) == 0 {
		return adminV1.ErrorBadRequest("文件内容为空")
	}
	// 体积先判（大文件不必再做内容检查）
	if len(file) > otoscopyPDFMaxSize {
		return adminV1.ErrorBadRequest("文件超过 10MB 上限")
	}
	// 魔数校验：不接受伪装成 .pdf 的其它格式
	if !bytes.HasPrefix(file, pdfMagic) {
		return adminV1.ErrorBadRequest("仅支持 PDF 文件")
	}
	return nil
}

// persistOtoscopyReport 写 OSS + 落库（拆出以守方法 ≤20 行）。
func (s *DoctorService) persistOtoscopyReport(ctx context.Context, req *screeningV1.UploadOtoscopyReportRequest, subject *ent.Subject) (*screeningV1.UploadOtoscopyReportResponse, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("未认证")
	}
	// 对象键：按受试者与时间分片，同一受试者多次上传互不覆盖
	ref := ossObjectRef{
		Bucket:      otoscopyBucket,
		Key:         buildOtoscopyObjectKey(subject.SubjectNo, req.GetFileName()),
		ContentType: "application/pdf",
	}
	// 三方调用日志（GLOBAL 日志规范）
	s.log.WithContext(ctx).Infof("【医生端-耳镜报告上传】调用远程接口-MinIO写入, 请求=bucket:%s key:%s size:%d",
		ref.Bucket, ref.Key, len(req.GetFile()))
	if err = putOSSObject(ctx, s.minioClient, ref, req.GetFile()); err != nil {
		s.log.WithContext(ctx).Errorf("耳镜报告写入对象存储失败 key=%s: %v", ref.Key, err)
		return nil, adminV1.ErrorInternalServerError("耳镜报告上传失败")
	}
	created, err := s.otoscopyReportRepo.Create(ctx, buildOtoscopyEntity(req, subject, ref, operator.GetUserId()))
	if err != nil {
		return nil, err
	}
	return &screeningV1.UploadOtoscopyReportResponse{Report: toOtoscopyReportInfo(created)}, nil
}

// buildOtoscopyEntity 组装存档实体（页数解析失败置 0，不阻断上传）。
func buildOtoscopyEntity(req *screeningV1.UploadOtoscopyReportRequest, subject *ent.Subject, ref ossObjectRef, operatorID uint32) *ent.RptOtoscopyReport {
	return &ent.RptOtoscopyReport{
		SubjectID:  subject.ID,
		Bucket:     ref.Bucket,
		ObjectKey:  ref.Key,
		FileName:   req.GetFileName(),
		FileSize:   int64(len(req.GetFile())),
		PageCount:  countPDFPages(req.GetFile()),
		UploadedBy: operatorID,
		TenantID:   subject.TenantID,
	}
}

// pdfConfig pdfcpu 调用配置。
// ⚠️ 绝不能传 nil：pdfcpu 内部会对 nil 配置解引用，直接 nil pointer panic
// （实测 api.PageCount(r, nil) 对合法 PDF 也 panic，换成默认配置即正常）。
func pdfConfig() *model.Configuration {
	return model.NewDefaultConfiguration()
}

// countPDFPages 解析 PDF 页数；解析失败返回 0（仅作展示与体积预估参考，不作为校验门槛）。
// ⚠️ pdfcpu 对结构损坏的 PDF 会 **panic 而非返回 error**（内部 fault.Catch 未覆盖全部路径），
// 故必须用 recover 兜住——否则一份损坏的上传文件即可打挂请求 goroutine。
func countPDFPages(data []byte) (pages int32) {
	// 解析失败/panic 一律降级为 0，不阻断上传
	defer func() {
		if r := recover(); r != nil {
			pages = 0
		}
	}()
	count, err := api.PageCount(bytes.NewReader(data), pdfConfig())
	if err != nil {
		return 0
	}
	return int32(count)
}

// buildOtoscopyObjectKey 组装对象键：{HS号}/otoscopy/{时间戳}-{安全文件名}.pdf。
func buildOtoscopyObjectKey(subjectNo, fileName string) string {
	return fmt.Sprintf("%s/otoscopy/%d-%s", subjectNo, time.Now().UnixNano(), sanitizeFileName(fileName))
}

// sanitizeFileName 归一化文件名：去路径分隔符与空白，兜底 report.pdf（防路径穿越写坏对象键）。
func sanitizeFileName(name string) string {
	cleaned := strings.TrimSpace(name)
	// 非 UTF-8 文件名（如客户端以 GBK 提交）会让对象存储直接拒收
	// 「Object name with non UTF-8 strings are not supported」并冒成 500，
	// 根因完全不可见——此处统一降级为兜底名，保证对象键恒为合法 UTF-8。
	if !utf8.ValidString(cleaned) {
		return "report.pdf"
	}
	cleaned = strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_").Replace(cleaned)
	// 空名或全被替换掉时给一个稳定兜底名
	if cleaned == "" {
		return "report.pdf"
	}
	return cleaned
}

// ListOtoscopyReports 查询某受试记录的耳镜 PDF 存档列表（时间倒序）。
func (s *DoctorService) ListOtoscopyReports(ctx context.Context, req *screeningV1.ListOtoscopyReportsRequest) (*screeningV1.ListOtoscopyReportsResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-耳镜报告列表】subjectId=%d", req.GetSubjectId())
	// 入口校验
	if req == nil || req.GetSubjectId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 租户隔离由 ent TenantPrivacy 自动注入
	items, err := s.otoscopyReportRepo.ListBySubjectID(ctx, req.GetSubjectId())
	if err != nil {
		return nil, err
	}
	out := make([]*screeningV1.OtoscopyReportInfo, 0, len(items))
	for _, it := range items {
		out = append(out, toOtoscopyReportInfo(it))
	}
	return &screeningV1.ListOtoscopyReportsResponse{Items: out}, nil
}

// toOtoscopyReportInfo 存档实体 → proto DTO（下载地址走既有报告下载路由同款相对路径）。
func toOtoscopyReportInfo(e *ent.RptOtoscopyReport) *screeningV1.OtoscopyReportInfo {
	if e == nil {
		return nil
	}
	info := &screeningV1.OtoscopyReportInfo{
		Id:          e.ID,
		SubjectId:   e.SubjectID,
		FileName:    e.FileName,
		FileSize:    e.FileSize,
		PageCount:   e.PageCount,
		UploadedBy:  e.UploadedBy,
		DownloadUrl: fmt.Sprintf("/admin/v1/doctor/otoscopy-reports/%d/download", e.ID),
	}
	// created_at 可能为 nil（mixin.TimeAt 无 Default），空串表示未知时间
	if e.CreatedAt != nil {
		info.CreatedAt = e.CreatedAt.Format(time.RFC3339)
	}
	return info
}

// DownloadOtoscopyReport 下载耳镜 PDF 存档（附件流由手动路由承载）。
func (s *DoctorService) DownloadOtoscopyReport(ctx context.Context, req *screeningV1.DownloadOtoscopyReportRequest) (*screeningV1.DownloadOtoscopyReportResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-耳镜报告下载】id=%d", req.GetId())
	// 入口校验
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 租户隔离由 ent TenantPrivacy 自动注入，跨租户记录查不到
	record, err := s.otoscopyReportRepo.GetByID(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, adminV1.ErrorNotFound("耳镜报告不存在")
	}
	return s.readOtoscopyObject(ctx, record)
}

// readOtoscopyObject 从对象存储取回原件字节（拆出以守方法 ≤20 行）。
func (s *DoctorService) readOtoscopyObject(ctx context.Context, record *ent.RptOtoscopyReport) (*screeningV1.DownloadOtoscopyReportResponse, error) {
	ref := ossObjectRef{Bucket: record.Bucket, Key: record.ObjectKey}
	s.log.WithContext(ctx).Infof("【医生端-耳镜报告下载】调用远程接口-MinIO读取, 请求=bucket:%s key:%s", ref.Bucket, ref.Key)
	data, err := fetchOSSObject(ctx, s.minioClient, ref)
	if err != nil {
		s.log.WithContext(ctx).Errorf("耳镜报告读取失败 key=%s: %v", ref.Key, err)
		return nil, adminV1.ErrorInternalServerError("耳镜报告读取失败")
	}
	return &screeningV1.DownloadOtoscopyReportResponse{File: data, FileName: record.FileName}, nil
}

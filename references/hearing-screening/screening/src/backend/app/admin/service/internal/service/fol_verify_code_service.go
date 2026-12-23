package service

import (
	"context"
	"fmt"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/hibiken/asynq"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"go-wind-admin/pkg/codegen"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/qrcodegen"
	"go-wind-admin/pkg/task"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
)

// FolVerifyCodeService 核销码服务（FOL-R06/R07）。
// 职责：① 核销码明文生成（crypto/rand 8 位 + 全局唯一冲突重试 ≤5）；
//
//	② 二维码图片异步生成（Asynq 投递 → 渲染 → MinIO → 回写 verify_qr_image_url）。
//
// 图片生成走 Asynq 不阻塞预约事务；未就绪时降级展示明文核销码（FOL-R06）。
type FolVerifyCodeService struct {
	log *log.Helper

	minioClient   *oss.MinIOClient            // MinIO/OSS 上传
	journeyRepo   *data.FolSubjectJourneyRepo // 唯一性校验 + 图片 URL 回写
	subjectRepo   *data.SubjectRepo           // 受试者编号（QR 落款 footer）
	taskScheduler TaskScheduler               // Asynq 投递（asynq_server.RegisterTaskScheduler 注入，nil-safe）
}

// NewFolVerifyCodeService 构造核销码服务（构造函数豁免 ≤4 参数红线）。
func NewFolVerifyCodeService(
	ctx *bootstrap.Context,
	minioClient *oss.MinIOClient,
	journeyRepo *data.FolSubjectJourneyRepo,
	subjectRepo *data.SubjectRepo,
) *FolVerifyCodeService {
	return &FolVerifyCodeService{
		log:         ctx.NewLoggerHelper("service/fol/verify-code"),
		minioClient: minioClient,
		journeyRepo: journeyRepo,
		subjectRepo: subjectRepo,
	}
}

// RegisterTaskScheduler 注入 Asynq 调度器（asynq_server 装配时调用；未注入时图片生成降级跳过）。
func (s *FolVerifyCodeService) RegisterTaskScheduler(scheduler TaskScheduler) {
	s.taskScheduler = scheduler
}

// GenerateCode 生成 8 位纯数字核销码（crypto/rand，全局唯一冲突重试 ≤5，FOL-R07）。
// 禁 math/rand；冲突重试耗尽返回"系统繁忙"+ log.error。
func (s *FolVerifyCodeService) GenerateCode(ctx context.Context) (string, error) {
	// 冲突重试 ≤5 次（空间 10^8，安全阈值 n<10^4）
	for i := 0; i < 5; i++ {
		code, err := codegen.RandomDigits8()
		if err != nil {
			s.log.Errorf("生成核销码随机数失败: %s", err.Error())
			return "", adminV1.ErrorInternalServerError("系统繁忙，请稍后重试")
		}
		// 唯一性校验：未被占用 = 可用（P0-5 修复：改用 ExistsByVerifyCode 返回 bool 判定，
		// 避免误用 ent.IsNotFound 判定 repo 已转译的 kratos 错误——原极性反转致正常码恒返回"核销码无效"）
		exists, err := s.journeyRepo.ExistsByVerifyCode(ctx, code)
		if err != nil {
			return "", err
		}
		if !exists {
			return code, nil
		}
		// 已被占用（撞码）→ 冲突重试
	}
	s.log.Errorf("核销码生成冲突重试 5 次仍冲突")
	return "", adminV1.ErrorInternalServerError("系统繁忙，请稍后重试")
}

// EnqueueImageGeneration 投递核销码二维码图片异步生成任务（预约事务提交后调用，不阻塞）。
// taskScheduler 未接线时降级跳过（明文核销码已落库，不影响核销，FOL-R06）。
func (s *FolVerifyCodeService) EnqueueImageGeneration(_ context.Context, subjectRecordId uint32, verifyCode string) {
	// scheduler 未注入（如未走 asynq_server 装配）→ 降级记日志
	if s.taskScheduler == nil {
		s.log.Warnf("taskScheduler 未注入，核销码图片异步生成跳过 subjectRecordId=%d", subjectRecordId)
		return
	}
	// 投递 Asynq 任务（默认队列，最大重试 3 次对齐 ACT-R38 由 asynq 配置保证）
	payload := &task.FolVerifyImageTaskData{SubjectRecordId: subjectRecordId, VerifyCode: verifyCode}
	if err := s.taskScheduler.NewTask(task.FolVerifyImageTaskType, payload, asynq.MaxRetry(3)); err != nil {
		s.log.Errorf("投递核销码图片任务失败 subjectRecordId=%d: %s", subjectRecordId, err.Error())
	}
}

// AsyncGenerateImage Asynq handler：渲染核销码二维码 → 上传 MinIO → 回写 verify_qr_image_url（FOL-R06）。
// 基础设施失败返回 err 交由 Asynq 重试（≤3 次）；载荷非法返回 nil 不重试。
func (s *FolVerifyCodeService) AsyncGenerateImage(taskType string, taskData *task.FolVerifyImageTaskData) error {
	// 载荷非法：重试无意义，记日志返回 nil
	if taskData == nil || taskData.SubjectRecordId == 0 || taskData.VerifyCode == "" {
		s.log.Errorf("[%s] 无效任务载荷", taskType)
		return nil
	}
	// 系统视图上下文（后台任务无用户 JWT）
	ctx := appViewer.NewSystemViewerContext(context.Background())
	s.log.Infof("[%s] 开始生成核销码图片 subjectRecordId=%d", taskType, taskData.SubjectRecordId)
	// 渲染 PNG（footer = 受试者编号落款，设计 §4.6）
	pngData, err := s.renderVerifyPng(ctx, taskData.SubjectRecordId, taskData.VerifyCode)
	if err != nil {
		return err // 渲染失败交 Asynq 重试
	}
	// 上传 MinIO（固定对象键覆盖写，regenerate 复用同路径）
	objectName := fmt.Sprintf("followup/qrcode/%d.png", taskData.SubjectRecordId)
	_, _, downloadUrl, err := s.minioClient.UploadFile(ctx, oss.ContentTypeToBucketName("image/png"), objectName, "image/png", pngData)
	if err != nil {
		s.log.Errorf("[%s] 上传核销码图片失败 subjectRecordId=%d: %s", taskType, taskData.SubjectRecordId, err.Error())
		return err
	}
	// 回写 verify_qr_image_url（不递增 version）
	if err = s.journeyRepo.UpdateVerifyQrImageURL(ctx, taskData.SubjectRecordId, downloadUrl); err != nil {
		s.log.Errorf("[%s] 回写核销码图片URL失败 subjectRecordId=%d: %s", taskType, taskData.SubjectRecordId, err.Error())
		return err
	}
	s.log.Infof("[%s] 核销码图片生成完成 subjectRecordId=%d url=%s", taskType, taskData.SubjectRecordId, downloadUrl)
	return nil
}

// renderVerifyPng 渲染核销码二维码 PNG（内容=核销码，footer=受试者编号落款）。
func (s *FolVerifyCodeService) renderVerifyPng(ctx context.Context, subjectRecordId uint32, verifyCode string) ([]byte, error) {
	// footer 取受试者编号（journey.subject_id → dat_subjects.subject_no）
	footer := s.fetchSubjectNoForFooter(ctx, subjectRecordId)
	pngData, err := qrcodegen.RenderQrPng(verifyCode, footer)
	if err != nil {
		s.log.Errorf("渲染核销码二维码失败 subjectRecordId=%d: %s", subjectRecordId, err.Error())
		return nil, err
	}
	return pngData, nil
}

// fetchSubjectNoForFooter 取受试者编号（QR 落款；查不到返空字符串不阻塞渲染）。
func (s *FolVerifyCodeService) fetchSubjectNoForFooter(ctx context.Context, subjectRecordId uint32) string {
	// journey → subject_id → dat_subjects.subject_no
	journey, err := s.journeyRepo.GetByID(ctx, subjectRecordId)
	if err != nil || journey == nil {
		return ""
	}
	subjects, err := s.subjectRepo.ListByIDs(ctx, []uint32{journey.SubjectID})
	if err != nil || len(subjects) == 0 {
		return ""
	}
	return subjects[0].SubjectNo
}

// randomDigits8 已抽至公共包 pkg/codegen.RandomDigits8（回访核销码与券核销码共用，DRY）。

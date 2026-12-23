package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	crudViewer "github.com/tx7do/go-crud/viewer"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/otoxml"
	"go-wind-admin/pkg/task"
)

const (
	deviceFileBucket  = "device-files"
	deviceFileMaxSize = 50 << 20 // 50MB 上限（BR-08 设备采集通道口径，PRD v1.3 已修订）
)

// DeviceFileService 设备文件服务 / Device file service
// 覆盖：设备上传通道（API Key 鉴权）、异步解析、后台管理查询（B9/B10 递进补齐）。
type DeviceFileService struct {
	adminV1.DeviceFileServiceHTTPServer

	log *log.Helper

	repo    *data.DeviceFileRepo // 设备文件仓储
	mc      *oss.MinIOClient     // 对象存储客户端
	apiKeys *DeviceAPIKeyStore   // 设备 API Key 白名单
	matcher SubjectRecordMatcher // 受试记录关联器

	taskScheduler TaskScheduler // Asynq 任务调度器（Asynq server 初始化时注入）
}

// NewDeviceFileService 创建设备文件服务
func NewDeviceFileService(
	ctx *bootstrap.Context,
	repo *data.DeviceFileRepo,
	mc *oss.MinIOClient,
	apiKeys *DeviceAPIKeyStore,
	matcher SubjectRecordMatcher,
) *DeviceFileService {
	return &DeviceFileService{
		log:     ctx.NewLoggerHelper("service/device-file"),
		repo:    repo,
		mc:      mc,
		apiKeys: apiKeys,
		matcher: matcher,
	}
}

// RegisterTaskScheduler 由 Asynq server 初始化时注入任务调度器
func (s *DeviceFileService) RegisterTaskScheduler(scheduler TaskScheduler) {
	s.taskScheduler = scheduler
}

// VerifyAPIKey 供上传路由做设备鉴权
func (s *DeviceFileService) VerifyAPIKey(key string) (string, bool) {
	return s.apiKeys.Verify(key)
}

// Upload 接收设备文件：入参校验 → 哈希校验 → 去重 → 存 MinIO → 落元数据 → 投递解析任务
func (s *DeviceFileService) Upload(ctx context.Context, req *screeningV1.UploadDeviceFileRequest) (*screeningV1.UploadDeviceFileResponse, error) {
	if req == nil || len(req.GetFile()) == 0 {
		return nil, adminV1.ErrorBadRequest("文件内容为空")
	}
	// 接口入口日志（全局日志规范）
	s.log.Infof("【设备文件-上传】请求 device=%s fileName=%s size=%d hash=%s",
		req.GetDeviceName(), req.GetFileName(), len(req.GetFile()), req.GetFileHash())
	// 体积校验
	if len(req.GetFile()) > deviceFileMaxSize {
		return nil, adminV1.ErrorBadRequest("文件超过 50MB 上限")
	}
	// 扩展名校验
	ext := strings.ToLower(filepath.Ext(req.GetFileName()))
	if ext != ".gnd" && ext != ".xml" {
		return nil, adminV1.ErrorBadRequest("仅支持 .gnd/.xml 文件")
	}
	// 内容嗅探（BR-08：扩展名之外还须校验文件内容；multipart 的 Content-Type 客户端可伪造，不予采信）
	if !otoxml.IsProbablyXML(req.GetFile()) {
		return nil, adminV1.ErrorBadRequest("文件内容不是合法的 XML")
	}

	// 复算哈希对比声明值，防传输损坏
	sum := sha256.Sum256(req.GetFile())
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, req.GetFileHash()) {
		return nil, adminV1.ErrorBadRequest("文件哈希不符，传输可能损坏")
	}

	// 去重：同哈希已存在直接返回成功
	existing, err := s.repo.GetByHash(ctx, actualHash)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return &screeningV1.UploadDeviceFileResponse{FileId: existing.ID, Duplicated: true}, nil
	}

	// 存 MinIO（键含哈希：采集端重试覆盖同一对象，天然幂等）
	if err = s.mc.EnsureBucketExists(ctx, deviceFileBucket); err != nil {
		s.log.Errorf("ensure device file bucket failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("对象存储不可用")
	}
	key := fmt.Sprintf("%s/%s/%s%s", req.GetDeviceName(), time.Now().Format("200601"), actualHash, ext)
	if err = s.putObject(ctx, deviceFileBucket, key, req.GetFile()); err != nil {
		return nil, err
	}

	// 设备端修改时间解析失败以接收时间兜底（G-6）
	modifiedAt, parseErr := time.Parse(time.RFC3339, req.GetFileModifiedAt())
	if parseErr != nil {
		modifiedAt = time.Now()
	}
	fileID, err := s.repo.CreateReceived(ctx,
		req.GetFileName(), actualHash, req.GetDeviceName(),
		deviceFileBucket, key, uint64(len(req.GetFile())), modifiedAt,
	)
	if err != nil {
		// 并发同哈希上传兜底：两请求同时通过 GetByHash 空检后，后到者撞 file_hash 唯一索引；
		// 复查命中即按去重成功返回，避免设备端收到 500 无限重试
		if again, qErr := s.repo.GetByHash(ctx, actualHash); qErr == nil && again != nil {
			return &screeningV1.UploadDeviceFileResponse{FileId: again.ID, Duplicated: true}, nil
		}
		return nil, err
	}

	// 投递异步解析任务
	s.enqueueParse(fileID)

	return &screeningV1.UploadDeviceFileResponse{FileId: fileID, Duplicated: false}, nil
}

// putObject 写入对象存储。
// 单桶模式（阿里云 OSS）下逻辑桶名 device-files 降级为对象键前缀，多桶模式（自建 MinIO）为恒等映射
func (s *DeviceFileService) putObject(ctx context.Context, bucket, key string, data []byte) error {
	// 委托共享助手(计划 805779 抽公共,行为不变)
	if err := putOSSObject(ctx, s.mc, ossObjectRef{Bucket: bucket, Key: key, ContentType: "application/xml"}, data); err != nil {
		s.log.Errorf("put device file to minio failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("文件存储失败")
	}
	return nil
}

// fetchObject 按元数据取回对象原始字节（解析与下载共用）。
// 桶名解析口径与 putObject 一致，落库存的是逻辑桶名，读取时再降级
func (s *DeviceFileService) fetchObject(ctx context.Context, bucket, key string) ([]byte, error) {
	// 委托共享助手(计划 805779 抽公共,行为不变);读取失败多为网络/对象缺失,交调用方处置
	data, err := fetchOSSObject(ctx, s.mc, ossObjectRef{Bucket: bucket, Key: key})
	if err != nil {
		s.log.Errorf("fetch device file object failed: %s", err.Error())
		return nil, err
	}
	return data, nil
}

// enqueueDatBackfill 投递 DAT 设备回填任务(文件到达"已关联"后触发;计划 220945 任务 0009 钩子)。
// 入队失败/调度器未注册仅告警不阻断既有链路(K-7);绑定缺失由回填任务自行跳过。
func (s *DeviceFileService) enqueueDatBackfill(fileID uint32) {
	if s.taskScheduler == nil {
		s.log.Warnf("task scheduler 未注册,文件 %d 暂不回填", fileID)
		return
	}
	if err := s.taskScheduler.NewTask(task.DatBackfillTaskType,
		&task.DatBackfillTaskData{FileId: fileID}); err != nil {
		s.log.Errorf("enqueue dat backfill task failed: %s", err.Error())
	}
}

// enqueueParse 投递解析任务；调度器未就绪时仅告警（文件停留 received，可通过重新解析补偿）
func (s *DeviceFileService) enqueueParse(fileID uint32) {
	if s.taskScheduler == nil {
		s.log.Warnf("task scheduler 未注册，文件 %d 暂不解析", fileID)
		return
	}
	if err := s.taskScheduler.NewTask(task.DeviceFileParseTaskType,
		&task.DeviceFileParseTaskData{FileId: fileID}); err != nil {
		s.log.Errorf("enqueue device file parse task failed: %s", err.Error())
	}
}

// markParseFailed 落解析失败终态：XML 非法属业务失败，记失败原因后不重试（返回 nil）。
// 落状态本身失败属基础设施故障，返回 err 交 Asynq 退避重试
func (s *DeviceFileService) markParseFailed(ctx context.Context, taskType string, fileID uint32, parseErr error) error {
	s.log.Errorf("[%s] 设备文件 %d 解析失败: %s", taskType, fileID, parseErr.Error())
	if err := s.repo.MarkParseFailed(ctx, fileID, parseErr.Error()); err != nil {
		s.log.Errorf("[%s] 设备文件 %d 解析失败状态落库失败: %s", taskType, fileID, err.Error())
		return err
	}
	return nil
}

// AsyncParse 设备文件解析任务：取 MinIO 原始文件 → 按 xml_trans.md 协议解析 →
// 全部 Action 结构化落库 → 按 ClientId 自动关联受试记录。
// 错误分类（设计文档 §3.4）：载荷非法/XML 非法不重试；基础设施失败返回 err 交 Asynq 退避重试。
func (s *DeviceFileService) AsyncParse(taskType string, taskData *task.DeviceFileParseTaskData) error {
	// 载荷非法：重试无意义，记日志返回 nil
	if taskData == nil || taskData.FileId == 0 {
		s.log.Errorf("[%s] 无效任务载荷", taskType)
		return nil
	}
	ctx := appViewer.NewSystemViewerContext(context.Background())
	s.log.Infof("[%s] 开始解析设备文件 %d", taskType, taskData.FileId)

	// 读取文件元数据（查库失败交给 Asynq 重试）
	f, err := s.repo.GetEnt(ctx, taskData.FileId)
	if err != nil {
		s.log.Errorf("[%s] 读取设备文件 %d 元数据失败: %s", taskType, taskData.FileId, err.Error())
		return err
	}

	// 取回 MinIO 原始文件（基础设施失败交给 Asynq 重试；错误日志已在 fetchObject 内记录）
	fileData, err := s.fetchObject(ctx, f.StorageBucket, f.StorageKey)
	if err != nil {
		return err
	}

	// 解析 Session（编码归一在 ParseSession 内完成）
	sess, err := otoxml.ParseSession(fileData)
	if err != nil {
		// XML 本身非法属业务失败：落状态不重试
		return s.markParseFailed(ctx, taskType, f.ID, err)
	}

	// 全部 Action 结构化落库（行锁事务内整批替换，重解析幂等）
	drafts, namespaces := buildActionDrafts(sess)
	if err = s.repo.ReplaceActions(ctx, f.ID, drafts); err != nil {
		s.log.Errorf("[%s] 设备文件 %d 解析结果落库失败: %s", taskType, f.ID, err.Error())
		return err
	}

	// 关联裁决：重解析保留既有关联；空 ClientId 直接进待关联池（R1④）
	status := "pending_assoc"
	subjectRecordID := f.SubjectRecordID // 重解析保留既有关联
	if subjectRecordID == 0 && sess.Client.ID != "" {
		id, ok, matchErr := s.matcher.MatchByClientID(ctx, sess.Client.ID)
		// 关联查询失败不阻塞解析：记日志后按未命中处理，文件仍入待关联池等人工处置
		if matchErr != nil {
			s.log.Errorf("[%s] 设备文件 %d 按 ClientId[%s] 匹配受试记录失败: %s",
				taskType, f.ID, sess.Client.ID, matchErr.Error())
		} else if ok {
			subjectRecordID = id
		}
	}
	if subjectRecordID != 0 {
		status = "associated"
	}
	// 终态回写（行锁内以 DB 最新行裁决，解析期间的手动关联不被覆盖）
	if err = s.repo.UpdateParsed(ctx, f.ID, sess.Client, namespaces, status, subjectRecordID); err != nil {
		s.log.Errorf("[%s] 设备文件 %d 解析终态回写失败: %s", taskType, f.ID, err.Error())
		return err
	}
	s.log.Infof("[%s] 设备文件 %d 解析完成 actions=%d status=%s", taskType, f.ID, len(drafts), status)
	// DAT 回填钩子:解析后已关联(自动命中/重解析保留关联)即投递回填(覆盖触发 1/3)
	if status == "associated" {
		s.enqueueDatBackfill(f.ID)
	}
	return nil
}

// List 分页查询设备文件（后台管理）
func (s *DeviceFileService) List(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListDeviceFileResponse, error) {
	return s.repo.List(ctx, req)
}

// Get 查询设备文件详情
func (s *DeviceFileService) Get(ctx context.Context, req *screeningV1.GetDeviceFileRequest) (*screeningV1.DeviceFile, error) {
	return s.repo.Get(ctx, req)
}

// ListActions 查询文件的解析结果列表
func (s *DeviceFileService) ListActions(ctx context.Context, req *screeningV1.ListDeviceFileActionRequest) (*screeningV1.ListDeviceFileActionResponse, error) {
	if req == nil || req.GetDeviceFileId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.repo.ListActions(ctx, req.GetDeviceFileId())
}

// Download 下载原始设备文件（DEV-05 验收：下载文件与上传原件一致；原始 .gnd 是检测凭证 R6）
func (s *DeviceFileService) Download(ctx context.Context, req *screeningV1.DownloadDeviceFileRequest) (*screeningV1.DownloadDeviceFileResponse, error) {
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	f, err := s.repo.GetEnt(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 从 MinIO 取回原始字节，逐字节与上传原件一致
	fileData, err := s.fetchObject(ctx, f.StorageBucket, f.StorageKey)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("读取原始文件失败")
	}
	return &screeningV1.DownloadDeviceFileResponse{
		FileName: f.FileName,
		Mime:     "application/xml",
		File:     fileData,
	}, nil
}

// Associate 手动关联设备文件到受试记录（待关联池处置入口）。
func (s *DeviceFileService) Associate(ctx context.Context, req *screeningV1.AssociateDeviceFileRequest) (*emptypb.Empty, error) {
	// 入参校验（全局规范：对外接口必须输入校验）
	if req == nil || req.GetId() == 0 || req.GetSubjectRecordId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 接口入口日志（全局日志规范）
	s.log.Infof("【设备文件-手动关联】请求 id=%d subjectRecordId=%d", req.GetId(), req.GetSubjectRecordId())
	f, err := s.repo.GetEnt(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 关联前置校验：文件状态 + 受试记录存在性
	if err = s.associatePrecheck(ctx, f.Status, req.GetSubjectRecordId()); err != nil {
		return nil, err
	}
	if err = s.repo.SetAssociation(ctx, req.GetId(), req.GetSubjectRecordId()); err != nil {
		return nil, err
	}
	// DAT 回填钩子:手动关联成功即投递回填(覆盖触发 2)
	s.enqueueDatBackfill(req.GetId())
	return &emptypb.Empty{}, nil
}

// associatePrecheck 手动关联前置校验：文件状态可关联（§4.5 非法流转拦截）+ 受试记录存在性
//（PRD 遗留开放项闭合：DAT sys_dat_subjects 已落库，直查 ID 防脏引用）。
func (s *DeviceFileService) associatePrecheck(ctx context.Context, status string, subjectRecordID uint32) error {
	// 状态预检：received/parse_failed 不可手动关联
	if status != "pending_assoc" && status != "associated" {
		return adminV1.ErrorBadRequest("当前状态不可关联，请先完成解析")
	}
	// 存在性 + 租户归属校验（P1-5）：设备文件无租户上下文，以 SystemViewer 全局读取目标受试记录租户，
	// 再按操作人租户比对，防跨租户关联构成写入通道（否则会以受害租户身份落检测结果、推进其旅程）。
	subjectTenantID, exists, err := s.repo.GetSubjectTenantID(appViewer.NewSystemViewerContext(ctx), subjectRecordID)
	if err != nil {
		return err
	}
	// 不存在返回业务文案（前端契约 §1.2：message 直接 toast）
	if !exists {
		return adminV1.ErrorBadRequest("受试记录不存在，请确认后重新选择")
	}
	// 租户上下文须与受试记录租户一致；平台/系统视图（tenant=0）放行（保留平台运维与内部回填能力）
	if v, ok := crudViewer.FromContext(ctx); ok && v.IsTenantContext() && uint32(v.TenantID()) != subjectTenantID {
		// 不泄露他租户记录存在，按不存在处理
		return adminV1.ErrorBadRequest("受试记录不存在，请确认后重新选择")
	}
	return nil
}

// Reparse 重新投递解析任务（解析失败或映射升级后使用）。
// 对齐 PRD §5.10.1 状态机：从 parse_failed 触发时先回置 received 并清空失败原因；
// pending_assoc/associated 触发时状态不回置，由解析完成后按结果落状态（已关联保留关联）。
func (s *DeviceFileService) Reparse(ctx context.Context, req *screeningV1.ReparseDeviceFileRequest) (*emptypb.Empty, error) {
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	f, err := s.repo.GetEnt(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if s.taskScheduler == nil {
		return nil, adminV1.ErrorInternalServerError("任务调度器未就绪")
	}
	// 解析失败态回置已接收（PRD 状态机流转），其余状态保持
	if f.Status == "parse_failed" {
		if err = s.repo.ResetToReceived(ctx, req.GetId()); err != nil {
			return nil, err
		}
	}
	if err := s.taskScheduler.NewTask(task.DeviceFileParseTaskType,
		&task.DeviceFileParseTaskData{FileId: req.GetId()}); err != nil {
		s.log.Errorf("enqueue reparse task failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("投递解析任务失败")
	}
	return &emptypb.Empty{}, nil
}

// buildActionDrafts 将 Session 内全部 Action 转为落库草稿，并汇总命名空间列表
func buildActionDrafts(sess *otoxml.Session) ([]data.DeviceFileActionDraft, string) {
	drafts := make([]data.DeviceFileActionDraft, 0, len(sess.Actions))
	nsSet := map[string]struct{}{}
	var nsList []string
	for _, a := range sess.Actions {
		// 汇总去重后的命名空间列表（保持出现顺序）
		if _, seen := nsSet[a.Namespace]; !seen && a.Namespace != "" {
			nsSet[a.Namespace] = struct{}{}
			nsList = append(nsList, a.Namespace)
		}
		// 归类 + 强类型抽取（抽取失败降级仅通用 JSON，不阻塞整个文件）
		category, typed := otoxml.ExtractTyped(a)
		parsed := map[string]any{}
		if generic, err := otoxml.ToGenericJSON(a.PublicXML); err == nil {
			parsed["generic"] = generic
		}
		if typed != nil {
			parsed["typed"] = typed
		}
		parsedJSON, err := json.Marshal(parsed)
		if err != nil {
			parsedJSON = []byte("{}")
		}
		drafts = append(drafts, data.DeviceFileActionDraft{
			DataType:        a.DataType,
			FormatNamespace: a.Namespace,
			Category:        category,
			Description:     a.Description,
			ActionTime:      a.DateTime,
			ParsedJSON:      string(parsedJSON),
		})
	}
	return drafts, strings.Join(nsList, ",")
}

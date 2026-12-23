package service

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/minio/minio-go/v7"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/otoxml"
	"go-wind-admin/pkg/task"
)

// DatBackfillService DAT 设备回填引擎(计划 220945 任务 0009,设计 §3.3):
// 已关联设备文件 → 绑定组合 DEVICE 条目映射取数(mapping_eval,预览即生产) → 检测结果落库
// (G-8 幂等/人工优先/COMPUTED 守卫由仓储写入口执行) → PTA 重算 → SR-3 首条推进 TESTING。
// 触发:文件关联(自动/手动)/已关联重解析完成/绑定建立换绑(0008 批量入队)。
type DatBackfillService struct {
	log *log.Helper

	subjectRepo   *data.SubjectRepo
	resultRepo    *data.TestResultRepo
	activityRepo  *data.ActivityRepo
	comboItemRepo *data.TstTestComboItemRepo
	itemRepo      *data.TstTestItemRepo
	deviceRepo    *data.DeviceFileRepo
	operationRepo *data.OperationAuditLogRepo
	mc            *oss.MinIOClient
}

// NewDatBackfillService 构造 DAT 回填引擎。
func NewDatBackfillService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	resultRepo *data.TestResultRepo,
	activityRepo *data.ActivityRepo,
	comboItemRepo *data.TstTestComboItemRepo,
	itemRepo *data.TstTestItemRepo,
	deviceRepo *data.DeviceFileRepo,
	operationRepo *data.OperationAuditLogRepo,
	mc *oss.MinIOClient,
) *DatBackfillService {
	return &DatBackfillService{
		log:           ctx.NewLoggerHelper("dat/backfill"),
		subjectRepo:   subjectRepo,
		resultRepo:    resultRepo,
		activityRepo:  activityRepo,
		comboItemRepo: comboItemRepo,
		itemRepo:      itemRepo,
		deviceRepo:    deviceRepo,
		operationRepo: operationRepo,
		mc:            mc,
	}
}

// AsyncBackfill dat:backfill 任务入口(Asynq subscriber)。
// 错误分类对齐 DEV AsyncParse:载荷/业务性跳过返回 nil 不重试;基础设施失败返回 err 交退避重试。
func (s *DatBackfillService) AsyncBackfill(taskType string, td *task.DatBackfillTaskData) error {
	// 载荷非法:重试无意义
	if td == nil || td.FileId == 0 {
		s.log.Errorf("[%s] 回填任务载荷非法", taskType)
		return nil
	}
	// 异步上下文无 viewer:SystemViewer 跨租户执行(结果行租户取自受试记录)
	ctx := appViewer.NewSystemViewerContext(context.Background())
	f, err := s.deviceRepo.GetEnt(ctx, td.FileId)
	if err != nil {
		return err
	}
	// 未关联:跳过(触发端已保证,防御性)
	if f.SubjectRecordID == 0 {
		s.log.Warnf("[%s] 文件 %d 未关联受试记录,跳过回填", taskType, td.FileId)
		return nil
	}
	subject, err := s.subjectRepo.GetEntityAdmin(ctx, f.SubjectRecordID)
	if err != nil {
		return err
	}
	// 关联悬空(记录被删属异常数据):跳过留日志
	if subject == nil {
		s.log.Errorf("[%s] 文件 %d 关联的受试记录 %d 不存在,跳过回填", taskType, td.FileId, f.SubjectRecordID)
		return nil
	}
	return s.backfillFile(ctx, taskType, f, subject)
}

// backfillFile 单文件回填主流程:取原始文件 → 解析 → 事务写入 → system 审计。
func (s *DatBackfillService) backfillFile(ctx context.Context, taskType string, f *ent.DeviceFile, subject *ent.Subject) error {
	// 原始文件取回(MinIO 失败属基础设施,交重试)
	fileData, err := s.fetchObject(ctx, f.StorageBucket, f.StorageKey)
	if err != nil {
		return err
	}
	// 解析(XML 非法属业务失败:解析任务已落失败态,回填直接跳过)
	sess, err := otoxml.ParseSession(fileData)
	if err != nil {
		s.log.Errorf("[%s] 文件 %d 解析失败,跳过回填: %s", taskType, f.ID, err.Error())
		return nil
	}
	summary, err := s.backfillTx(ctx, f, subject, sess)
	if err != nil {
		return err
	}
	s.log.Infof("[%s] 文件 %d 回填完成: %s", taskType, f.ID, summary)
	// system 身份操作审计(按文件汇总一条,失败仅告警)
	s.auditBackfill(ctx, f, subject, summary)
	return nil
}

// fetchObject 按元数据取回对象原始字节(桶名解析口径与 DEV putObject 一致)。
func (s *DatBackfillService) fetchObject(ctx context.Context, bucket, key string) ([]byte, error) {
	bucketName, objectName := s.mc.ResolveBucketObject(bucket, key)
	obj, err := s.mc.GetClient().GetObject(ctx, bucketName, objectName, minio.GetObjectOptions{})
	if err != nil {
		s.log.Errorf("get device file object failed: %s", err.Error())
		return nil, err
	}
	defer obj.Close()
	// 读取失败多为网络/对象缺失,交 Asynq 重试
	fileData, err := io.ReadAll(obj)
	if err != nil {
		s.log.Errorf("read device file object failed: %s", err.Error())
		return nil, err
	}
	return fileData, nil
}

// backfillTx 回填事务:绑定行锁(C-3)→ 映射取数 → 逐条目设备写入 → PTA → SR-3。
func (s *DatBackfillService) backfillTx(ctx context.Context, f *ent.DeviceFile, subject *ent.Subject, sess *otoxml.Session) (string, error) {
	summary := "无绑定,跳过"
	err := data.WithTx(ctx, s.subjectRepo.Client().Client(), func(tx *ent.Tx) error {
		// ACT 活动行 FOR UPDATE(C-3 互斥切源自 binding 行锁,与换绑/录入串行化)
		act, aerr := s.activityRepo.LockByCodeInTx(ctx, tx, subject.ActivityCode)
		if aerr != nil {
			return aerr
		}
		// 未关联活动或未配组合:跳过(解析结果仍在设备文件管理可查;活动配组合后自动补回填)
		if act == nil || act.TestComboID == nil {
			s.log.Warnf("场次 %s 未绑定测试组合,文件 %d 跳过回填", subject.ActivityCode, f.ID)
			return nil
		}
		defs, derr := s.loadComboDefs(ctx, tx, *act.TestComboID)
		if derr != nil {
			return derr
		}
		mappings := buildBackfillMappings(defs, s.log)
		if len(mappings) == 0 {
			summary = "组合无可回填的DEVICE条目映射"
			return nil
		}
		// 取数(预览即生产:与 TST-03 预览同一 Evaluate)
		evalResults := otoxml.Evaluate(sess.Actions, mappings)
		var werr error
		summary, werr = s.applyEvalResults(ctx, tx, f, subject, defs, evalResults)
		return werr
	})
	return summary, err
}

// loadComboDefs 组合条目定义批量载入(一次 IN,禁 N+1)。
func (s *DatBackfillService) loadComboDefs(ctx context.Context, tx *ent.Tx, comboID uint32) (map[uint32]*ent.TstTestItem, error) {
	mounts, err := s.comboItemRepo.ListByComboIDInTx(ctx, tx, comboID)
	if err != nil {
		return nil, err
	}
	ids := make([]uint32, 0, len(mounts))
	for _, m := range mounts {
		ids = append(ids, m.TestItemID)
	}
	items, err := s.itemRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	defs := make(map[uint32]*ent.TstTestItem, len(items))
	for _, it := range items {
		defs[it.ID] = it
	}
	return defs, nil
}

// applyEvalResults 逐条目命中写入(source=DEVICE)→ PTA 重算 → SR-3 首条推进。
func (s *DatBackfillService) applyEvalResults(
	ctx context.Context, tx *ent.Tx, f *ent.DeviceFile, subject *ent.Subject,
	defs map[uint32]*ent.TstTestItem, evalResults map[uint32]*otoxml.EvalResult,
) (string, error) {
	// SR-3 首条判定基准(写入前)
	hadAny, err := s.resultRepo.HasAnyInTx(ctx, tx, subject.ID)
	if err != nil {
		return "", err
	}
	fallback := backfillFallbackTime(f)
	hit, applied := 0, 0
	touched := make([]string, 0, len(evalResults))
	// system 身份写入:操作人置空(created_by NULL=系统,审计另有汇总行)
	var operator *uint32
	for id, ev := range evalResults {
		if ev == nil || !ev.Hit {
			continue
		}
		hit++
		def := defs[id]
		w, ok := buildDeviceWrite(def, ev, fallback, f.ID, s.log)
		if !ok {
			continue
		}
		_, app, serr := s.resultRepo.SaveDeviceInTx(ctx, tx, subject.ID, subject.ActivityCode, subject.TenantID, operator, w)
		if serr != nil {
			return "", serr
		}
		if app {
			applied++
			touched = append(touched, def.Code)
		}
	}
	// PTA 重算(共享实现,与人工录入同源)
	if applied > 0 {
		if perr := applyPTARecompute(ctx, tx, s.resultRepo, subject.ID, subject.ActivityCode, subject.TenantID, operator, defs, touched); perr != nil {
			return "", perr
		}
		// SR-3:首条检测结果推进 TESTING(G-8 幂等下重复文件不重复推进)
		if !hadAny {
			if _, aerr := s.subjectRepo.AdvanceJourneyInTx(ctx, tx, subject.ID, entsubject.JourneyStatusTesting); aerr != nil {
				return "", aerr
			}
		}
	}
	return fmt.Sprintf("hit=%d applied=%d(G-8跳过=%d)", hit, applied, hit-applied), nil
}

// auditBackfill system 身份操作审计(按文件汇总一条,BR-03;失败仅告警不阻断)。
func (s *DatBackfillService) auditBackfill(ctx context.Context, f *ent.DeviceFile, subject *ent.Subject, summary string) {
	username := "system"
	resourceType := "dat_backfill"
	resourceID := uintToStr(f.ID)
	after := fmt.Sprintf(`{"fileId":%d,"subjectRecordId":%d,"activityCode":"%s","summary":"%s"}`,
		f.ID, subject.ID, subject.ActivityCode, summary)
	success := true
	req := &auditV1.CreateOperationAuditLogRequest{Data: &auditV1.OperationAuditLog{
		TenantId:     subject.TenantID,
		Username:     &username,
		ResourceType: &resourceType,
		ResourceId:   &resourceID,
		AfterData:    &after,
		Success:      &success,
	}}
	if err := s.operationRepo.Create(ctx, req); err != nil {
		s.log.Warnf("backfill audit write failed: %v", err)
	}
}

// buildBackfillMappings 组合条目 → 映射集:仅 entry_mode=DEVICE 且映射合法的条目参与
// (复用 TST 严格校验器 validateMappingStrict,"预览即生产行为";非法映射跳过留日志)。
func buildBackfillMappings(defs map[uint32]*ent.TstTestItem, logger *log.Helper) map[uint32]*otoxml.ItemMapping {
	mappings := make(map[uint32]*otoxml.ItemMapping, len(defs))
	for id, def := range defs {
		// 仅设备录入条目参与回填
		if string(def.EntryMode) != "DEVICE" || def.XMLMapping == nil {
			continue
		}
		raw := strings.TrimSpace(*def.XMLMapping)
		if raw == "" {
			continue
		}
		dataType := hearingtestV1.DataType(hearingtestV1.DataType_value[string(def.DataType)])
		side := hearingtestV1.Side(hearingtestV1.Side_value[string(def.Side)])
		m, err := validateMappingStrict(raw, dataType, side)
		if err != nil {
			// 存量映射非法:跳过该条目(TST 编辑期已拦,防御旧数据)
			if logger != nil {
				logger.Warnf("条目[%s]映射非法,跳过回填: %v", def.Code, err)
			}
			continue
		}
		mappings[id] = m
	}
	return mappings
}

// buildDeviceWrite 取数结果 → 设备写入载荷:NUMBER 解析数值(失败跳过),ENUM/TEXT 透传字符串;
// 测量时间取 Action DateTime(G-6/G-8),解析失败回落文件修改时间。
func buildDeviceWrite(def *ent.TstTestItem, ev *otoxml.EvalResult, fallback time.Time, fileID uint32, logger *log.Helper) (data.DeviceWrite, bool) {
	w := data.DeviceWrite{
		ItemID:     def.ID,
		ItemCode:   def.Code,
		MeasuredAt: parseActionTime(actionTimeOf(ev), fallback),
		FileID:     fileID,
	}
	// 值转换按条目数据类型
	if string(def.DataType) == "NUMBER" {
		v, err := strconv.ParseFloat(strings.TrimSpace(ev.Value), 64)
		if err != nil {
			// 设备值非数值(协议异常):跳过该条目,人工兜底
			if logger != nil {
				logger.Warnf("条目[%s]设备值非数值(%q),跳过", def.Code, ev.Value)
			}
			return w, false
		}
		w.ValueNum = &v
		return w, true
	}
	// ENUM/TEXT:规范化字符串透传(设备真值,即使不在选项集也留存)
	w.ValueStr = trans.Ptr(ev.Value)
	return w, true
}

// actionTimeOf 取数来源 Action 的测量时间原文(来源缺失返回空串走回落)。
func actionTimeOf(ev *otoxml.EvalResult) string {
	if ev == nil || ev.SourceAction == nil {
		return ""
	}
	return ev.SourceAction.ActionTime
}

// parseActionTime 设备时间原文解析(RFC3339 系),失败回落 fallback(G-8 比较基准可用即可)。
func parseActionTime(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	// 按常见形态逐一尝试(4.92 实测为带纳秒+时区的 ISO 形态)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t
		}
	}
	return fallback
}

// backfillFallbackTime 测量时间回落基准:文件修改时间 → 当前时间(审计口径 G-6)。
func backfillFallbackTime(f *ent.DeviceFile) time.Time {
	// Optional 无 Nillable:零值判空
	if !f.FileModifiedAt.IsZero() {
		return f.FileModifiedAt
	}
	return time.Now()
}

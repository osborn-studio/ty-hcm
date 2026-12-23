package service

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/task"
)

// DatSessionBindingService DAT 场次-组合绑定服务(切源 ACT:绑定关系由 sys_act_activities.test_combo_id 承载,接口契约保留)。
// 守卫:PUBLISHED 非模板校验 / 有检测数据禁换绑(FOR UPDATE 互斥 C-3)/ 绑定即补回填(设计 §5.6 规则 4)。
type DatSessionBindingService struct {
	adminV1.DatSessionBindingServiceHTTPServer

	log *log.Helper

	subjectRepo   *data.SubjectRepo
	resultRepo    *data.TestResultRepo
	activityRepo  *data.ActivityRepo
	comboRepo     *data.TstTestComboRepo
	comboItemRepo *data.TstTestComboItemRepo
	deviceRepo    *data.DeviceFileRepo

	// 回填任务调度器(asynq_server 注入;0009 落 subscriber 前为 nil,入队跳过仅告警)
	taskScheduler TaskScheduler
}

// NewDatSessionBindingService 构造 DAT 场次绑定服务。
func NewDatSessionBindingService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	resultRepo *data.TestResultRepo,
	activityRepo *data.ActivityRepo,
	comboRepo *data.TstTestComboRepo,
	comboItemRepo *data.TstTestComboItemRepo,
	deviceRepo *data.DeviceFileRepo,
) *DatSessionBindingService {
	return &DatSessionBindingService{
		log:           ctx.NewLoggerHelper("dat/session-binding/service"),
		subjectRepo:   subjectRepo,
		resultRepo:    resultRepo,
		activityRepo:  activityRepo,
		comboRepo:     comboRepo,
		comboItemRepo: comboItemRepo,
		deviceRepo:    deviceRepo,
	}
}

// RegisterTaskScheduler 注入 Asynq 调度器(asynq_server 启动时调用,对齐 DeviceFileService 形态)。
func (s *DatSessionBindingService) RegisterTaskScheduler(scheduler TaskScheduler) {
	s.taskScheduler = scheduler
}

// Get 查询场次绑定(切源:读 act.test_combo_id;未关联活动或未配组合返回空 binding,属正常态;命中时装饰组合名与条目数)。
func (s *DatSessionBindingService) Get(ctx context.Context, req *screeningV1.GetSessionBindingRequest) (*screeningV1.GetSessionBindingResponse, error) {
	s.log.Infof("【DAT-场次绑定查询】请求=%s", req.String())
	if req == nil || req.GetActivityCode() == "" {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 切源:从 ACT 活动读 test_combo_id(接口契约保留,DTO 数据源切 ACT)
	act, err := s.activityRepo.GetByCodeOrNil(ctx, req.GetActivityCode())
	if err != nil {
		return nil, err
	}
	// 未关联活动或未配组合:空响应(未绑定态)
	if act == nil || act.TestComboID == nil {
		return &screeningV1.GetSessionBindingResponse{}, nil
	}
	dto, err := s.decorateBinding(ctx, act)
	if err != nil {
		return nil, err
	}
	return &screeningV1.GetSessionBindingResponse{Binding: dto}, nil
}

// decorateBinding ACT 活动行 → 绑定 DTO(切源自 binding 行;字段映射 act,组合名/条目数装饰保留)。
func (s *DatSessionBindingService) decorateBinding(ctx context.Context, act *ent.ActActivity) (*screeningV1.SessionComboBinding, error) {
	// 解引用(调用方守卫已保证 TestComboID 非 nil)
	comboID := *act.TestComboID
	code := ""
	if act.Code != nil {
		code = *act.Code
	}
	dto := &screeningV1.SessionComboBinding{
		Id:           &act.ID,
		ActivityCode: &code,
		ComboId:      &comboID,
		CreatedBy:    act.CreatedBy,
		UpdatedBy:    act.UpdatedBy,
		CreatedAt:    timePtrToPb(act.CreatedAt),
		UpdatedAt:    timePtrToPb(act.UpdatedAt),
	}
	// 组合名装饰(组合被删属异常数据,降级只回 ID)
	combo, err := s.comboRepo.GetOne(ctx, comboID)
	if err != nil {
		if !ent.IsNotFound(err) {
			s.log.Errorf("load combo for binding failed: %s", err.Error())
			return nil, adminV1.ErrorInternalServerError("query combo failed")
		}
		return dto, nil
	}
	dto.ComboName = &combo.Name
	// 条目数装饰
	count, cerr := s.comboItemRepo.CountByComboID(ctx, comboID)
	if cerr == nil {
		n := uint32(count)
		dto.ComboItemCount = &n
	}
	return dto, nil
}

// Bind 绑定/换绑测试组合(切源:写 act.test_combo_id;设计 §5.6 规则 1~4)。
func (s *DatSessionBindingService) Bind(ctx context.Context, req *screeningV1.BindSessionComboRequest) (*screeningV1.SessionComboBinding, error) {
	s.log.Infof("【DAT-场次绑定】请求=%s", req.String())
	if req == nil || req.GetActivityCode() == "" || req.GetComboId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 场次必须在合法清单内(库内 distinct 口径)
	if err = s.assertSessionExists(ctx, req.GetActivityCode()); err != nil {
		return nil, err
	}
	// 组合守卫(存在/非模板/已发布)
	combo, err := s.assertComboBindable(ctx, req.GetComboId(), req.GetActivityCode())
	if err != nil {
		return nil, err
	}
	actRow, changed, err := s.bindTx(ctx, req, operator.UserId)
	if err != nil {
		return nil, err
	}
	// 绑定即补回填(换绑/首绑均触发;入队失败仅告警不阻断)
	if changed {
		s.enqueueSessionBackfill(ctx, req.GetActivityCode())
	}
	activityCode := req.GetActivityCode()
	comboID := req.GetComboId()
	dto := &screeningV1.SessionComboBinding{
		Id:           &actRow.ID,
		ActivityCode: &activityCode,
		ComboId:      &comboID,
		ComboName:    &combo.Name,
	}
	return dto, nil
}

// assertSessionExists 场次存在性校验(库内 distinct 为准,PRD §5.6 异常处理)。
func (s *DatSessionBindingService) assertSessionExists(ctx context.Context, code string) error {
	aggs, err := s.subjectRepo.AggregateSessions(ctx)
	if err != nil {
		return err
	}
	for _, a := range aggs {
		if a.ActivityCode == code {
			return nil
		}
	}
	return adminV1.ErrorBadRequest("场次不存在(须在场次清单内)")
}

// assertComboBindable 组合可绑校验:存在/非模板/PUBLISHED(LOCKED 仅当已是本场次当前绑定时幂等放行)。
func (s *DatSessionBindingService) assertComboBindable(ctx context.Context, comboID uint32, activityCode string) (*ent.TstTestCombo, error) {
	combo, err := s.comboRepo.GetOne(ctx, comboID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorBadRequest("测试组合不存在")
		}
		s.log.Errorf("load combo failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query combo failed")
	}
	// 模板不可绑定
	if combo.IsTemplate {
		return nil, adminV1.ErrorBadRequest("模板不可绑定,请先基于模板创建组合")
	}
	switch string(combo.Status) {
	case "PUBLISHED":
		return combo, nil
	case "LOCKED":
		// 锁定组合仅幂等重绑放行(本场次当前已绑该组合;切源读 act.test_combo_id)
		act, gerr := s.activityRepo.GetByCodeOrNil(ctx, activityCode)
		if gerr == nil && act != nil && act.TestComboID != nil && *act.TestComboID == comboID {
			return combo, nil
		}
		return nil, adminV1.ErrorBadRequest("组合已锁定,不可绑定新场次")
	default:
		return nil, adminV1.ErrorBadRequest("组合未发布,不可绑定")
	}
}

// bindTx 绑定事务(C-3 互斥,切源自 binding):FOR UPDATE 锁 act 行 → 幂等/换绑守卫 → UpdateTestComboInTx。
// act 是主数据必然存在,无首绑分支。返回 (活动行, 是否发生变更)。
func (s *DatSessionBindingService) bindTx(ctx context.Context, req *screeningV1.BindSessionComboRequest, operatorId uint32) (*ent.ActActivity, bool, error) {
	var actRow *ent.ActActivity
	changed := false
	err := data.WithTx(ctx, s.subjectRepo.Client().Client(), func(tx *ent.Tx) error {
		// 切源:锁 act 行(act 主数据必然存在,无首绑分支)
		act, lerr := s.activityRepo.LockByCodeInTx(ctx, tx, req.GetActivityCode())
		if lerr != nil {
			return adminV1.ErrorInternalServerError("lock activity failed")
		}
		if act == nil {
			return adminV1.ErrorBadRequest("活动场次不存在")
		}
		// 幂等:已绑同组合直接成功
		if act.TestComboID != nil && *act.TestComboID == req.GetComboId() {
			actRow = act
			return nil
		}
		// 换绑守卫:已产生检测数据禁换(锁内 EXISTS,杜绝竞态)
		has, herr := s.resultRepo.ExistsByActivityInTx(ctx, tx, req.GetActivityCode())
		if herr != nil {
			return adminV1.ErrorInternalServerError("query results failed")
		}
		if has {
			return adminV1.ErrorConflict("已产生检测数据，不可更换测试组合")
		}
		// 换绑:更新 act.test_combo_id(递增 version 保乐观锁链)
		if uerr := s.activityRepo.UpdateTestComboInTx(ctx, tx, act.ID, req.GetComboId(), operatorId); uerr != nil {
			return adminV1.ErrorInternalServerError("update session binding failed")
		}
		actRow, changed = act, true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return actRow, changed, nil
}

// enqueueSessionBackfill 绑定即补回填:该场次全部已关联设备文件逐个投递 dat:backfill。
func (s *DatSessionBindingService) enqueueSessionBackfill(ctx context.Context, activityCode string) {
	// 调度器未注册(0009 前)跳过
	if s.taskScheduler == nil {
		s.log.Warnf("task scheduler 未注册,场次 %s 暂不补回填", activityCode)
		return
	}
	subjectIDs, err := s.subjectRepo.ListIDsByActivity(ctx, activityCode)
	if err != nil {
		s.log.Errorf("补回填圈选受试记录失败: %v", err)
		return
	}
	fileIDs, err := s.deviceRepo.ListIDsBySubjectRecords(ctx, subjectIDs)
	if err != nil {
		s.log.Errorf("补回填圈选设备文件失败: %v", err)
		return
	}
	// 逐文件入队(失败仅告警,Asynq 自身有重试)
	for _, fid := range fileIDs {
		if terr := s.taskScheduler.NewTask(task.DatBackfillTaskType, &task.DatBackfillTaskData{FileId: fid}); terr != nil {
			s.log.Errorf("补回填入队失败(file=%d): %v", fid, terr)
		}
	}
	s.log.Infof("场次 %s 绑定补回填入队完成(files=%d)", activityCode, len(fileIDs))
}

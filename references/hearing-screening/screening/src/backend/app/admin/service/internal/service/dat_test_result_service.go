package service

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	"go-wind-admin/pkg/middleware/auth"
)

// DatTestResultService DAT 检测结果服务(计划 220945 任务 0007):
// 检测录入页读写——按受试记录读全量结果 / 批量保存(校验矩阵/缺测/PTA 重算/TESTING 推进/绑定一致性)。
type DatTestResultService struct {
	adminV1.DatTestResultServiceHTTPServer

	log *log.Helper

	subjectRepo   *data.SubjectRepo
	resultRepo    *data.TestResultRepo
	activityRepo  *data.ActivityRepo
	comboRepo     *data.TstTestComboRepo
	comboItemRepo *data.TstTestComboItemRepo
	itemRepo      *data.TstTestItemRepo
	answerRepo    *data.SubjectAnswerRepo
	queItemRepo   *data.QuestionnaireItemRepo
	problemRepo   *data.ProblemRepo
	deviceRepo    *data.DeviceFileRepo
}

// NewDatTestResultService 构造 DAT 检测结果服务(构造函数豁免 ≤4 参数红线,对齐 QUE/TST 决策;
// comboRepo 服务首条数据锁定钩子(D-06);answer/queItem/problem/device 四仓储服务批量行数据接口,计划 555193 任务 0001)。
func NewDatTestResultService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	resultRepo *data.TestResultRepo,
	activityRepo *data.ActivityRepo,
	comboRepo *data.TstTestComboRepo,
	comboItemRepo *data.TstTestComboItemRepo,
	itemRepo *data.TstTestItemRepo,
	answerRepo *data.SubjectAnswerRepo,
	queItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
	deviceRepo *data.DeviceFileRepo,
) *DatTestResultService {
	return &DatTestResultService{
		log:           ctx.NewLoggerHelper("dat/test-result/service"),
		subjectRepo:   subjectRepo,
		resultRepo:    resultRepo,
		activityRepo:  activityRepo,
		comboRepo:     comboRepo,
		comboItemRepo: comboItemRepo,
		itemRepo:      itemRepo,
		answerRepo:    answerRepo,
		queItemRepo:   queItemRepo,
		problemRepo:   problemRepo,
		deviceRepo:    deviceRepo,
	}
}

// ListBySubject 按受试记录查全部检测结果(录入页/详情加载)。
func (s *DatTestResultService) ListBySubject(ctx context.Context, req *screeningV1.ListTestResultBySubjectRequest) (*screeningV1.ListTestResultResponse, error) {
	s.log.Infof("【DAT-检测结果列表】请求=%s", req.String())
	if req == nil || req.GetSubjectId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 受试记录存在性校验
	entity, err := s.subjectRepo.GetEntityAdmin(ctx, req.GetSubjectId())
	if err != nil {
		return nil, err
	}
	if entity == nil {
		return nil, adminV1.ErrorNotFound("受试记录不存在")
	}
	rows, err := s.resultRepo.ListBySubject(ctx, req.GetSubjectId())
	if err != nil {
		return nil, err
	}
	// 手工组装 proto
	items := make([]*screeningV1.TestResult, 0, len(rows))
	for _, row := range rows {
		items = append(items, toProtoTestResult(row))
	}
	return &screeningV1.ListTestResultResponse{Items: items}, nil
}

// BatchSave 批量保存检测结果(人工录入/修正/缺测;设计 §3.2 事务流)。
func (s *DatTestResultService) BatchSave(ctx context.Context, req *screeningV1.BatchSaveTestResultRequest) (*screeningV1.BatchSaveTestResultResponse, error) {
	s.log.Infof("【DAT-检测结果保存】请求=%s", req.String())
	if err := validateBatchSaveRequest(req); err != nil {
		return nil, err
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := s.subjectRepo.GetEntityAdmin(ctx, req.GetSubjectId())
	if err != nil {
		return nil, err
	}
	if entity == nil {
		return nil, adminV1.ErrorNotFound("受试记录不存在")
	}
	return s.batchSaveTx(ctx, entity, req, &operator.UserId)
}

// validateBatchSaveRequest 入口参数校验。
func validateBatchSaveRequest(req *screeningV1.BatchSaveTestResultRequest) error {
	if req == nil || req.GetSubjectId() == 0 {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetComboId() == 0 {
		return adminV1.ErrorBadRequest("comboId 必填")
	}
	if len(req.GetItems()) == 0 {
		return adminV1.ErrorBadRequest("items 不可为空")
	}
	return nil
}

// batchSaveTx 保存事务:绑定行锁→一致性→版本闸门→逐条目校验写入→PTA→状态推进。
// 主事务提交后,若为首条检测数据则 best-effort 触发组合锁定(D-06,对齐问卷 markQuestionnaireUsedBestEffort)。
func (s *DatTestResultService) batchSaveTx(ctx context.Context, entity *ent.Subject, req *screeningV1.BatchSaveTestResultRequest, operator *uint32) (*screeningV1.BatchSaveTestResultResponse, error) {
	var resp *screeningV1.BatchSaveTestResultResponse
	// 外层捕获首条标记与 comboID,供主事务提交后触发组合锁定钩子
	var firstData bool
	var comboID uint32
	err := data.WithTx(ctx, s.subjectRepo.Client().Client(), func(tx *ent.Tx) error {
		cid, defs, err := s.lockAndLoadCombo(ctx, tx, entity, req)
		if err != nil {
			return err
		}
		comboID = cid
		// 乐观锁版本闸门(rows=0 整体回滚)
		ok, gerr := s.subjectRepo.BumpLockVersionInTx(ctx, tx, entity.ID, req.GetLockVersion(), operator)
		if gerr != nil {
			return adminV1.ErrorInternalServerError("update lock version failed")
		}
		if !ok {
			return adminV1.ErrorConflict("数据已被他人修改，请刷新后重试")
		}
		// SR-3 首条判定基准(写入前)
		hadAny, herr := s.resultRepo.HasAnyInTx(ctx, tx, entity.ID)
		if herr != nil {
			return adminV1.ErrorInternalServerError("query results failed")
		}
		touched, werr := s.saveItems(ctx, tx, entity, req.GetItems(), defs, operator)
		if werr != nil {
			return werr
		}
		if perr := s.recomputePTA(ctx, tx, entity, defs, touched, operator); perr != nil {
			return perr
		}
		advanced, aerr := s.advanceIfFirst(ctx, tx, entity.ID, hadAny)
		if aerr != nil {
			return aerr
		}
		resp = buildBatchSaveResponse(entity, req.GetLockVersion()+1, advanced)
		// 透传首条标记与 comboID 给主事务提交后的锁定钩子(!hadAny=确定首条,比 advanced 更贴合「首条即锁」语义)
		firstData = !hadAny
		return nil
	})
	if err != nil {
		return nil, err
	}
	// 主事务已提交:首条检测数据 best-effort 锁定组合(失败仅 log,不回滚检测结果)
	if firstData && comboID != 0 {
		s.markComboUsedBestEffort(ctx, comboID)
	}
	return resp, nil
}

// markComboUsedBestEffort 触发 TST D-06 组合锁定(独立 best-effort 事务,永远 success)。
// 复刻问卷 markQuestionnaireUsedBestEffort 语义;失败仅 log.Error,不回滚检测结果(懒判定 isUsed 兜底)。
func (s *DatTestResultService) markComboUsedBestEffort(ctx context.Context, comboID uint32) {
	// 跨表事务:复用 comboRepo.Client + data.WithTx + MarkUsedInTx(自带幂等)
	if err := data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		_, err := s.comboRepo.MarkUsedInTx(ctx, tx, comboID)
		return err
	}); err != nil {
		// best-effort:不阻断检测主流程(懒判定 isUsed 兜底)
		s.log.Errorf("MarkTestComboUsed 失败(不回滚检测结果,懒判定兜底): %v", err)
	}
}

// lockAndLoadCombo 绑定行 FOR UPDATE(C-3)+ 组合一致性校验 + 组合条目定义批量载入。
// 返回 comboID 供调用方在首条检测数据时触发组合锁定钩子(D-06)。
func (s *DatTestResultService) lockAndLoadCombo(ctx context.Context, tx *ent.Tx, entity *ent.Subject, req *screeningV1.BatchSaveTestResultRequest) (uint32, map[uint32]*ent.TstTestItem, error) {
	// ACT 活动行 FOR UPDATE(C-3 互斥切源自 binding 行锁)
	act, err := s.activityRepo.LockByCodeInTx(ctx, tx, entity.ActivityCode)
	if err != nil {
		return 0, nil, adminV1.ErrorInternalServerError("lock activity failed")
	}
	if act == nil || act.TestComboID == nil {
		return 0, nil, adminV1.ErrorBadRequest("请先为本场次绑定测试组合")
	}
	comboID := *act.TestComboID
	// 防中途换绑:客户端所见组合与 act 当前 test_combo_id 比对(守卫已保证非 nil)
	if comboID != req.GetComboId() {
		return 0, nil, adminV1.ErrorConflict("场次测试组合已变更，请刷新")
	}
	// 组合条目定义(一次 IN 批量,禁 N+1)
	mounts, err := s.comboItemRepo.ListByComboIDInTx(ctx, tx, comboID)
	if err != nil {
		return 0, nil, adminV1.ErrorInternalServerError("query combo items failed")
	}
	ids := make([]uint32, 0, len(mounts))
	for _, m := range mounts {
		ids = append(ids, m.TestItemID)
	}
	items, err := s.itemRepo.GetByIDs(ctx, ids)
	if err != nil {
		return 0, nil, adminV1.ErrorInternalServerError("query test items failed")
	}
	defs := make(map[uint32]*ent.TstTestItem, len(items))
	for _, it := range items {
		defs[it.ID] = it
	}
	return comboID, defs, nil
}

// saveItems 逐条目校验并写入(source=MANUAL),返回触达的条目 code 集。
func (s *DatTestResultService) saveItems(
	ctx context.Context, tx *ent.Tx, entity *ent.Subject,
	items []*screeningV1.SaveResultItem, defs map[uint32]*ent.TstTestItem, operator *uint32,
) ([]string, error) {
	touched := make([]string, 0, len(items))
	for _, in := range items {
		def, ok := defs[in.GetItemId()]
		// 组合成员校验(defs 即组合全量条目)
		if !ok {
			return nil, adminV1.ErrorBadRequest("条目(%d)不在本场次测试组合内", in.GetItemId())
		}
		w, verr := validateSaveItem(def, in)
		if verr != nil {
			return nil, verr
		}
		if _, serr := s.resultRepo.SaveManualInTx(ctx, tx, entity.ID, entity.ActivityCode, entity.TenantID, operator, w); serr != nil {
			return nil, adminV1.ErrorInternalServerError("save test result failed")
		}
		touched = append(touched, def.Code)
	}
	return touched, nil
}

// recomputePTA 触达四频条目的侧别重算 PTA(共享实现 applyPTARecompute,人工与设备回填同源)。
func (s *DatTestResultService) recomputePTA(
	ctx context.Context, tx *ent.Tx, entity *ent.Subject,
	defs map[uint32]*ent.TstTestItem, touched []string, operator *uint32,
) error {
	return applyPTARecompute(ctx, tx, s.resultRepo, entity.ID, entity.ActivityCode, entity.TenantID, operator, defs, touched)
}

// advanceIfFirst SR-3:首条检测结果落库同事务推进 TESTING。
func (s *DatTestResultService) advanceIfFirst(ctx context.Context, tx *ent.Tx, subjectID uint32, hadAny bool) (bool, error) {
	// 已有结果:无需推进
	if hadAny {
		return false, nil
	}
	advanced, err := s.subjectRepo.AdvanceJourneyInTx(ctx, tx, subjectID, entsubject.JourneyStatusTesting)
	if err != nil {
		return false, adminV1.ErrorInternalServerError("advance journey failed")
	}
	return advanced, nil
}

// buildBatchSaveResponse 组装保存响应(最新版本号 + 当前旅程状态)。
func buildBatchSaveResponse(entity *ent.Subject, newVersion uint32, advanced bool) *screeningV1.BatchSaveTestResultResponse {
	status := entity.JourneyStatus
	// 本次推进则以 TESTING 为准(entity 为事务前快照)
	if advanced && data.JourneyRank(status) < data.JourneyRank(entsubject.JourneyStatusTesting) {
		status = entsubject.JourneyStatusTesting
	}
	js := toProtoJourney(status)
	return &screeningV1.BatchSaveTestResultResponse{
		LockVersion:   &newVersion,
		JourneyStatus: &js,
	}
}

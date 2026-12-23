package service

import (
	"context"
	"sort"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
)

// DatSubjectService DAT 受试记录服务(计划 220945 任务 0006):
// 场次清单(DAT-01/02)/受试记录列表与详情(脱敏与明文双路由,DAT-05)/基础信息编辑(DAT-03)/完成检测(SM-02)。
type DatSubjectService struct {
	adminV1.DatSubjectServiceHTTPServer

	log *log.Helper

	subjectRepo     *data.SubjectRepo
	resultRepo      *data.TestResultRepo
	comboRepo       *data.TstTestComboRepo
	comboItemRepo   *data.TstTestComboItemRepo
	itemRepo        *data.TstTestItemRepo
	activityRepo    *data.ActivityRepo
	dataAccessRepo  *data.DataAccessAuditLogRepo
	columnAssembler *DatColumnAssembler
	rptService      *RptReportService // RPT 报告自动生成挂接(完成检测触发,计划 805779 RPT-R02)
}

// NewDatSubjectService 构造 DAT 受试记录服务(构造函数豁免 ≤4 参数红线,对齐 QUE/TST 决策)。
func NewDatSubjectService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	resultRepo *data.TestResultRepo,
	comboRepo *data.TstTestComboRepo,
	comboItemRepo *data.TstTestComboItemRepo,
	itemRepo *data.TstTestItemRepo,
	activityRepo *data.ActivityRepo,
	dataAccessRepo *data.DataAccessAuditLogRepo,
	columnAssembler *DatColumnAssembler,
	rptService *RptReportService,
) *DatSubjectService {
	svc := &DatSubjectService{
		log:             ctx.NewLoggerHelper("dat/subject/service"),
		subjectRepo:     subjectRepo,
		resultRepo:      resultRepo,
		comboRepo:       comboRepo,
		comboItemRepo:   comboItemRepo,
		itemRepo:        itemRepo,
		activityRepo:    activityRepo,
		dataAccessRepo:  dataAccessRepo,
		columnAssembler: columnAssembler,
		rptService:      rptService,
	}
	// 存量状态订正(M-2,幂等;对齐 seedTstPresets 构造期同步执行形态,失败告警不阻断)
	svc.backfillJourney(ctx.Context())
	return svc
}

// backfillJourney 存量订正:有答卷仍 REGISTERED → SURVEYED(SystemViewer 跨租户全量)。
func (s *DatSubjectService) backfillJourney(ctx context.Context) {
	seedCtx := appViewer.NewSystemViewerContext(ctx)
	rows, err := s.subjectRepo.BackfillSurveyedJourney(seedCtx)
	if err != nil {
		s.log.Errorf("DAT 存量状态订正失败: %s", err.Error())
		return
	}
	s.log.Infof("DAT 存量状态订正完成(rows=%d)", rows)
}

// ListSessions DAT-01 场次清单:库内 distinct 为主 + ACT 活动装饰(dev 合流后真数据源),6 个月窗过滤,开始日期倒序。
func (s *DatSubjectService) ListSessions(ctx context.Context, req *screeningV1.ListSessionRequest) (*screeningV1.ListSessionResponse, error) {
	s.log.Infof("【DAT-场次清单】请求=%s", req.String())
	// 库内聚合(viewer 租户过滤)
	aggs, err := s.subjectRepo.AggregateSessions(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.buildSessionInfos(ctx, aggs)
	if err != nil {
		return nil, err
	}
	return &screeningV1.ListSessionResponse{Items: items}, nil
}

// sessionDecor 场次装饰数据(批量预载,组装期纯内存查,禁 N+1)。
type sessionDecor struct {
	starts     map[string]*time.Time       // code→开始日期
	comboIDs   map[string]uint32           // code→绑定组合ID
	comboNames map[uint32]string           // 组合ID→组合名
	acts       map[string]*ent.ActActivity // code→ACT 活动行(名称/地点装饰)
}

// buildSessionInfos 聚合行 → 场次信息(活动装饰 + 窗口过滤 + 绑定装饰 + 排序)。
func (s *DatSubjectService) buildSessionInfos(ctx context.Context, aggs []*data.SessionAgg) ([]*screeningV1.SessionInfo, error) {
	today := time.Now()
	kept := make([]*data.SessionAgg, 0, len(aggs))
	starts := make(map[string]*time.Time, len(aggs))
	// 窗口过滤:code 日期段为主,最早签到兜底;两者皆无则保留展示(防丢历史)
	for _, a := range aggs {
		start := sessionStartDate(a)
		if start != nil && !withinSixMonths(*start, today) {
			continue
		}
		starts[a.ActivityCode] = start
		kept = append(kept, a)
	}
	// ACT 活动批量装饰(真数据源替代 survey.yaml mock;未命中优雅退化)
	codes := make([]string, 0, len(kept))
	for _, a := range kept {
		codes = append(codes, a.ActivityCode)
	}
	acts, err := s.activityRepo.MapByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	// 从 ACT 活动主数据提取 comboID 并取组合名(切源自 loadBindingDecor,复用已查 acts 省一次往返)
	comboIDs, comboNames, err := s.loadComboDecor(ctx, acts)
	if err != nil {
		return nil, err
	}
	decor := &sessionDecor{starts: starts, comboIDs: comboIDs, comboNames: comboNames, acts: acts}
	return s.assembleSessionInfos(kept, decor), nil
}

// sessionStartDate 场次开始日期(D-8:code 日期段 → 最早签到兜底 → nil)。
func sessionStartDate(a *data.SessionAgg) *time.Time {
	// 主口径:编码日期段
	if d, ok := parseActivityStartDate(a.ActivityCode); ok {
		return &d
	}
	// 兜底:最早签到时间(可空)
	return a.EarliestAt
}

// loadComboDecor 从 ACT 活动行提取 comboID 并批量取组合名(切源自 loadBindingDecor;数据源由 binding 表改为 act.test_combo_id,复用已查 acts 省一次往返)。
func (s *DatSubjectService) loadComboDecor(ctx context.Context, acts map[string]*ent.ActActivity) (map[string]uint32, map[uint32]string, error) {
	// code→组合ID 去重收集(草稿未配组合 TestComboID=nil 跳过)
	comboIDs := make(map[string]uint32, len(acts))
	idSet := make([]uint32, 0, len(acts))
	for code, a := range acts {
		if a.TestComboID == nil {
			continue
		}
		comboIDs[code] = *a.TestComboID
		idSet = append(idSet, *a.TestComboID)
	}
	// 批量取组合名(禁 N+1)
	names := make(map[uint32]string, len(idSet))
	if len(idSet) == 0 {
		return comboIDs, names, nil
	}
	combos, err := s.comboRepo.GetByIDs(ctx, idSet)
	if err != nil {
		s.log.Errorf("load combos for sessions failed: %s", err.Error())
		return nil, nil, adminV1.ErrorInternalServerError("query combos failed")
	}
	for _, c := range combos {
		names[c.ID] = c.Name
	}
	return comboIDs, names, nil
}

// assembleSessionInfos 组装响应并按开始日期倒序(nil 日期沉底)。
func (s *DatSubjectService) assembleSessionInfos(
	aggs []*data.SessionAgg, decor *sessionDecor,
) []*screeningV1.SessionInfo {
	items := make([]*screeningV1.SessionInfo, 0, len(aggs))
	for _, a := range aggs {
		items = append(items, s.toSessionInfo(a, decor))
	}
	// 开始日期倒序,nil 沉底;同日按编码倒序稳定
	sort.SliceStable(items, func(i, j int) bool {
		di, dj := items[i].GetStartDate(), items[j].GetStartDate()
		if di != dj {
			return di > dj
		}
		return items[i].GetActivityCode() > items[j].GetActivityCode()
	})
	return items
}

// toSessionInfo 单场次组装(ACT 活动命中取显示名/地点,否则退化 code 原文,D-7)。
func (s *DatSubjectService) toSessionInfo(
	a *data.SessionAgg, decor *sessionDecor,
) *screeningV1.SessionInfo {
	name, location := a.ActivityCode, ""
	// ACT 活动装饰(未命中/已删除活动优雅退化;地点口径与 C 端一致:placeName 优先回退 address)
	if act := decor.acts[a.ActivityCode]; act != nil {
		if n := ptrToString(act.Name); n != "" {
			name = n
		}
		location = BuildActivityLocation(ptrToString(act.PlaceName), ptrToString(act.Address))
	}
	start := decor.starts[a.ActivityCode]
	startStr := ""
	if start != nil {
		startStr = start.Format("2006-01-02")
	}
	info := &screeningV1.SessionInfo{
		ActivityCode: &a.ActivityCode,
		Name:         &name,
		Location:     &location,
		StartDate:    &startStr,
		SubjectCount: &a.SubjectCount,
	}
	// 绑定装饰
	if id, ok := decor.comboIDs[a.ActivityCode]; ok {
		info.ComboId = &id
		if cn, ok2 := decor.comboNames[id]; ok2 {
			info.ComboName = &cn
		}
	}
	return info
}

// validateSessionParam DAT-02 服务端二次校验:场次参数必填 + 6 个月窗口(共享 assertSessionWindow)。
func (s *DatSubjectService) validateSessionParam(ctx context.Context, queryJSON string) error {
	code, ok := extractActivityCode(queryJSON)
	if !ok {
		return adminV1.ErrorBadRequest("场次参数必填")
	}
	return assertSessionWindow(ctx, s.subjectRepo, code)
}

// assertSessionWindow 场次 6 个月窗口校验(列表与导出共用):
// 编码日期段为主口径;格式异常按最早签到兜底;两者皆无则要求场次存在(D-8)。
func assertSessionWindow(ctx context.Context, subjectRepo *data.SubjectRepo, code string) error {
	// 主口径:编码日期段
	if d, parsed := parseActivityStartDate(code); parsed {
		if !withinSixMonths(d, time.Now()) {
			return adminV1.ErrorBadRequest("查询范围超出 6 个月限制")
		}
		return nil
	}
	// 兜底:按该场次最早签到时间判定(格式异常的历史编码)
	aggs, err := subjectRepo.AggregateSessions(ctx)
	if err != nil {
		return err
	}
	for _, a := range aggs {
		if a.ActivityCode == code {
			if a.EarliestAt != nil && !withinSixMonths(*a.EarliestAt, time.Now()) {
				return adminV1.ErrorBadRequest("查询范围超出 6 个月限制")
			}
			return nil
		}
	}
	return adminV1.ErrorBadRequest("场次不存在")
}

// List DAT-01/05 受试记录分页列表(默认脱敏;默认签到时间倒序)。
func (s *DatSubjectService) List(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListSubjectRecordResponse, error) {
	s.log.Infof("【DAT-受试记录列表】请求=%s", req.String())
	resp, err := s.listRecords(ctx, req)
	if err != nil {
		return nil, err
	}
	// 默认脱敏(明文走 ListPlain 独立路由)
	for _, item := range resp.Items {
		maskSubjectRecord(item)
	}
	return resp, nil
}

// ListPlain 明文列表(独立权限路由;每次调用写数据访问审计,PRD §5.5 规则 4)。
func (s *DatSubjectService) ListPlain(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListSubjectRecordResponse, error) {
	s.log.Infof("【DAT-受试记录明文列表】请求=%s", req.String())
	resp, err := s.listRecords(ctx, req)
	if err != nil {
		return nil, err
	}
	// 明文访问审计(best-effort 不阻断)
	s.auditPlainAccess(ctx, auditV1.DataAccessAuditLog_BULK_READ, "", uint32(len(resp.Items)))
	return resp, nil
}

// listRecords 列表公共路径:场次校验 + keyword 剥离 + 默认排序 + 分页查询。
func (s *DatSubjectService) listRecords(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListSubjectRecordResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 场次参数服务端二次校验(DAT-02)
	if err := s.validateSessionParam(ctx, req.GetQuery()); err != nil {
		return nil, err
	}
	// 服务端过滤键剥离(keyword 前缀 OR + 有无设备文件,防未知键破坏 DSL)
	filter, cleaned := extractSubjectFilters(req.GetQuery())
	if cleaned != req.GetQuery() {
		req.FilteringType = &paginationV1.PagingRequest_Query{Query: cleaned}
	}
	// 默认排序:签到时间倒序(前端未指定时;go-crud 约定 JSON 数组字符串)
	if req.GetOrderBy() == "" {
		req.OrderBy = trans.Ptr(`["-created_at"]`)
	}
	return s.subjectRepo.ListPaged(ctx, req, filter)
}

// Get 受试记录详情(默认脱敏)。
func (s *DatSubjectService) Get(ctx context.Context, req *screeningV1.GetSubjectRecordRequest) (*screeningV1.SubjectRecord, error) {
	s.log.Infof("【DAT-受试记录详情】请求=%s", req.String())
	dto, err := s.subjectRepo.GetRecord(ctx, req)
	if err != nil {
		return nil, err
	}
	maskSubjectRecord(dto)
	return dto, nil
}

// GetPlain 明文详情(编辑抽屉预填;写数据访问审计)。
func (s *DatSubjectService) GetPlain(ctx context.Context, req *screeningV1.GetSubjectRecordRequest) (*screeningV1.SubjectRecord, error) {
	s.log.Infof("【DAT-受试记录明文详情】请求=%s", req.String())
	dto, err := s.subjectRepo.GetRecord(ctx, req)
	if err != nil {
		return nil, err
	}
	// 明文访问审计(带对象 ID)
	s.auditPlainAccess(ctx, auditV1.DataAccessAuditLog_VIEW, uintToDataID(dto.GetId()), 1)
	return dto, nil
}

// auditPlainAccess 明文访问写 DataAccessAuditLog(设计 §4.4;失败仅告警)。
func (s *DatSubjectService) auditPlainAccess(ctx context.Context, accessType auditV1.DataAccessAuditLog_AccessType, dataID string, rows uint32) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.Warnf("plain access audit skip: no operator: %v", err)
		return
	}
	masked := false
	purpose := "DAT明文查看"
	table := "sys_dat_subjects"
	req := &auditV1.CreateDataAccessAuditLogRequest{Data: &auditV1.DataAccessAuditLog{
		TenantId:        operator.TenantId,
		UserId:          &operator.UserId,
		TableName:       &table,
		AccessType:      &accessType,
		AffectedRows:    &rows,
		DataMasked:      &masked,
		BusinessPurpose: &purpose,
	}}
	if dataID != "" {
		req.Data.DataId = &dataID
	}
	if aerr := s.dataAccessRepo.Create(ctx, req); aerr != nil {
		s.log.Warnf("plain access audit write failed: %v", aerr)
	}
}

// Update DAT-03 基础信息编辑:白名单字段 + 校验 + 乐观锁(BR-06)。
func (s *DatSubjectService) Update(ctx context.Context, req *screeningV1.UpdateSubjectRecordRequest) (*emptypb.Empty, error) {
	s.log.Infof("【DAT-编辑基础信息】请求=%s", req.String())
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 白名单/取值校验并生成 setter
	apply, err := buildBasicInfoApply(req)
	if err != nil {
		return nil, err
	}
	// 乐观锁条件更新(rows=0 → 404/409)
	if err = s.subjectRepo.UpdateBasicInfo(ctx, req.GetId(), req.GetLockVersion(), &operator.UserId, apply); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// CompleteTest SM-02 完成检测:幂等短路 → 绑定行锁 → 逐条目"有值或缺测"校验 → TESTED+筛查时间。
func (s *DatSubjectService) CompleteTest(ctx context.Context, req *screeningV1.CompleteTestRequest) (*screeningV1.CompleteTestResponse, error) {
	s.log.Infof("【DAT-完成检测】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := s.subjectRepo.GetEntityAdmin(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if entity == nil {
		return nil, adminV1.ErrorNotFound("受试记录不存在")
	}
	// 幂等短路:已完成直接成功(先于乐观锁校验,PRD §5.3 规则 7)
	if resp := completedShortcut(entity); resp != nil {
		return resp, nil
	}
	return s.completeTestTx(ctx, entity, req.GetLockVersion(), &operator.UserId)
}

// completedShortcut 已 TESTED(及之后)状态的幂等响应;未完成返回 nil。
func completedShortcut(entity *ent.Subject) *screeningV1.CompleteTestResponse {
	// rank 达到 TESTED 即视为已完成
	if data.JourneyRank(entity.JourneyStatus) < data.JourneyRank(entsubject.JourneyStatusTested) {
		return nil
	}
	return buildCompletedResponse(entity.JourneyStatus, entity.ScreenedAt, entity.LockVersion)
}

// completeTestTx 完成检测事务:绑定行锁(C-3)→ 校验 → 推进+筛查时间。
func (s *DatSubjectService) completeTestTx(ctx context.Context, entity *ent.Subject, lockVersion uint32, operator *uint32) (*screeningV1.CompleteTestResponse, error) {
	var resp *screeningV1.CompleteTestResponse
	err := data.WithTx(ctx, s.subjectRepo.Client().Client(), func(tx *ent.Tx) error {
		// ACT 活动行 FOR UPDATE(C-3 互斥切源自 binding 行锁,与录入/回填串行化)
		act, aerr := s.activityRepo.LockByCodeInTx(ctx, tx, entity.ActivityCode)
		if aerr != nil {
			return adminV1.ErrorInternalServerError("lock activity failed")
		}
		// 未关联活动或未配组合等价"未绑定"
		if act == nil || act.TestComboID == nil {
			return adminV1.ErrorBadRequest("请先为本场次绑定测试组合")
		}
		// 逐条目"有值或缺测"校验(COMPUTED 条目豁免:PTA 系统计算)
		unresolved, uerr := s.collectUnresolved(ctx, tx, entity.ID, *act.TestComboID)
		if uerr != nil {
			return uerr
		}
		if len(unresolved) > 0 {
			resp = &screeningV1.CompleteTestResponse{Unresolved: unresolved}
			completed := false
			resp.Completed = &completed
			return nil
		}
		return s.finalizeTest(ctx, tx, entity, lockVersion, operator, &resp)
	})
	if err != nil {
		return nil, err
	}
	// RPT 挂接:完成检测事务提交后投递报告自动生成(告警不阻断,RPT-R02;未完成/校验未过不触发)
	if resp.GetCompleted() && s.rptService != nil {
		s.rptService.EnqueueAutoGenerate(entity.ID)
	}
	return resp, nil
}

// finalizeTest 校验通过后的落库:条件推进 TESTED + 写筛查时间(乐观锁)。
func (s *DatSubjectService) finalizeTest(ctx context.Context, tx *ent.Tx, entity *ent.Subject, lockVersion uint32, operator *uint32, out **screeningV1.CompleteTestResponse) error {
	advanced, err := s.subjectRepo.AdvanceJourneyInTx(ctx, tx, entity.ID, entsubject.JourneyStatusTested)
	if err != nil {
		return adminV1.ErrorInternalServerError("advance journey failed")
	}
	// 并发已完成:幂等返回当前态(不写筛查时间)
	if !advanced {
		*out = buildCompletedResponse(entsubject.JourneyStatusTested, entity.ScreenedAt, entity.LockVersion)
		return nil
	}
	now := time.Now()
	ok, err := s.subjectRepo.SetScreenedAtInTx(ctx, tx, entity.ID, lockVersion, now, operator)
	if err != nil {
		return adminV1.ErrorInternalServerError("set screened_at failed")
	}
	// 版本冲突:整体回滚(状态推进一并回滚)
	if !ok {
		return adminV1.ErrorConflict("数据已被他人修改，请刷新后重试")
	}
	*out = buildCompletedResponse(entsubject.JourneyStatusTested, &now, lockVersion+1)
	return nil
}

// collectUnresolved 绑定组合逐条目校验:未处置=非 COMPUTED 且既无值也未缺测。
func (s *DatSubjectService) collectUnresolved(ctx context.Context, tx *ent.Tx, subjectID, comboID uint32) ([]*screeningV1.UnresolvedItem, error) {
	// 组合条目 + 条目定义 + 已录结果(三段批量)
	mounts, err := s.comboItemRepo.ListByComboIDInTx(ctx, tx, comboID)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("query combo items failed")
	}
	itemIDs := make([]uint32, 0, len(mounts))
	for _, m := range mounts {
		itemIDs = append(itemIDs, m.TestItemID)
	}
	items, err := s.itemRepo.GetByIDs(ctx, itemIDs)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("query test items failed")
	}
	results, err := s.resultRepo.ListBySubjectInTx(ctx, tx, subjectID)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("query test results failed")
	}
	return buildUnresolvedList(items, results), nil
}

// buildUnresolvedList 纯组装:按条目定义与结果行计算未处置清单。
func buildUnresolvedList(items []*ent.TstTestItem, results []*ent.TestResult) []*screeningV1.UnresolvedItem {
	// 结果按条目索引
	resolved := make(map[uint32]bool, len(results))
	for _, row := range results {
		resolved[row.ItemID] = resultResolved(row)
	}
	var out []*screeningV1.UnresolvedItem
	for _, it := range items {
		// PTA 等系统计算条目豁免(system-owned)
		if string(it.EntryMode) == "COMPUTED" {
			continue
		}
		if resolved[it.ID] {
			continue
		}
		id, code, name := it.ID, it.Code, it.Name
		out = append(out, &screeningV1.UnresolvedItem{ItemId: &id, ItemCode: &code, ItemName: &name})
	}
	return out
}

// resultResolved 结果行是否已处置:有值(数值/字符串)或已缺测标记。
func resultResolved(row *ent.TestResult) bool {
	return row.IsMissing || row.ValueNum != nil || row.ValueStr != ""
}

// buildCompletedResponse 组装完成态响应。
func buildCompletedResponse(status entsubject.JourneyStatus, screenedAt *time.Time, lockVersion uint32) *screeningV1.CompleteTestResponse {
	completed := true
	js := toProtoJourney(status)
	resp := &screeningV1.CompleteTestResponse{
		Completed:     &completed,
		JourneyStatus: &js,
		LockVersion:   &lockVersion,
	}
	if screenedAt != nil {
		resp.ScreenedAt = timestamppb.New(*screenedAt)
	}
	return resp
}

// toProtoJourney ent 旅程状态 → proto 枚举(值名精确对齐)。
func toProtoJourney(status entsubject.JourneyStatus) screeningV1.JourneyStatus {
	if v, ok := screeningV1.JourneyStatus_value[string(status)]; ok {
		return screeningV1.JourneyStatus(v)
	}
	return screeningV1.JourneyStatus_JOURNEY_STATUS_UNSPECIFIED
}

// uintToDataID 审计 data_id 组装(uint32 → 字符串)。
func uintToDataID(id uint32) string {
	if id == 0 {
		return ""
	}
	return uintToStr(id)
}

// uintToStr uint32 → 十进制字符串(轻量,避免 strconv 重复散落)。
func uintToStr(v uint32) string {
	// 快速路径
	if v == 0 {
		return "0"
	}
	var buf [10]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// buildBasicInfoApply 编辑白名单校验并生成 ent setter(仅基础信息组,PRD §5.3 规则 1~2)。
func buildBasicInfoApply(req *screeningV1.UpdateSubjectRecordRequest) (func(*ent.SubjectUpdate), error) {
	paths := req.GetUpdateMask().GetPaths()
	if len(paths) == 0 {
		return nil, adminV1.ErrorBadRequest("updateMask 必填")
	}
	setters := make([]func(*ent.SubjectUpdate), 0, len(paths))
	for _, p := range paths {
		// id 为资源标识非编辑字段:前端 makeUpdateMask 平台约定恒附加,静默跳过
		if p == "id" {
			continue
		}
		setter, err := basicInfoSetter(p, req.Data)
		if err != nil {
			return nil, err
		}
		setters = append(setters, setter)
	}
	return func(u *ent.SubjectUpdate) {
		for _, fn := range setters {
			fn(u)
		}
	}, nil
}

// basicInfoSetter 单字段白名单分派(subject_no/journey_status/screened_at 等一律拒改)。
func basicInfoSetter(path string, d *screeningV1.SubjectRecord) (func(*ent.SubjectUpdate), error) {
	switch path {
	case "name":
		return nameSetter(d)
	case "age":
		return ageSetter(d)
	case "gender":
		return genderSetter(d)
	case "phone":
		return phoneSetter(d)
	case "accept_follow_up", "acceptFollowUp":
		return acceptFollowUpSetter(d), nil
	default:
		return nil, adminV1.ErrorBadRequest("字段不可编辑: %s", path)
	}
}

// nameSetter 姓名 setter(≤50 字符;nil→清空回待补录)。
func nameSetter(d *screeningV1.SubjectRecord) (func(*ent.SubjectUpdate), error) {
	name := d.GetName()
	if len([]rune(name)) > 50 {
		return nil, adminV1.ErrorBadRequest("姓名长度超限(≤50)")
	}
	return func(u *ent.SubjectUpdate) { u.SetName(name) }, nil
}

// ageSetter 年龄 setter(0~150;nil→清空)。
func ageSetter(d *screeningV1.SubjectRecord) (func(*ent.SubjectUpdate), error) {
	if d.Age == nil {
		return func(u *ent.SubjectUpdate) { u.ClearAge() }, nil
	}
	if d.GetAge() > 150 {
		return nil, adminV1.ErrorBadRequest("年龄超出范围(0~150)")
	}
	age := d.GetAge()
	return func(u *ent.SubjectUpdate) { u.SetAge(age) }, nil
}

// genderSetter 性别 setter(枚举校验;nil→UNKNOWN)。
func genderSetter(d *screeningV1.SubjectRecord) (func(*ent.SubjectUpdate), error) {
	g := entsubject.GenderUnknown
	if d.Gender != nil {
		name, ok := screeningV1.Gender_name[int32(d.GetGender())]
		if !ok || d.GetGender() == screeningV1.Gender_GENDER_UNSPECIFIED {
			return nil, adminV1.ErrorBadRequest("性别取值非法")
		}
		g = entsubject.Gender(name)
	}
	return func(u *ent.SubjectUpdate) { u.SetGender(g) }, nil
}

// phoneSetter 手机号 setter(^1\d{10}$ 或空;nil→清空)。
func phoneSetter(d *screeningV1.SubjectRecord) (func(*ent.SubjectUpdate), error) {
	phone := d.GetPhone()
	if phone != "" && !datPhonePattern.MatchString(phone) {
		return nil, adminV1.ErrorBadRequest("手机号格式不正确")
	}
	return func(u *ent.SubjectUpdate) { u.SetPhone(phone) }, nil
}

// acceptFollowUpSetter 回访意愿 setter(三态:nil→清空回未知)。
func acceptFollowUpSetter(d *screeningV1.SubjectRecord) func(*ent.SubjectUpdate) {
	if d.AcceptFollowUp == nil {
		return func(u *ent.SubjectUpdate) { u.ClearAcceptFollowUp() }
	}
	v := d.GetAcceptFollowUp()
	return func(u *ent.SubjectUpdate) { u.SetAcceptFollowUp(v) }
}

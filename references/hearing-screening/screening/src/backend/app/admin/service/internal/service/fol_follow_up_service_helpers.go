package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	"go-wind-admin/pkg/middleware/auth"
)

// followupListFilter 名单过滤条件（解析自 PagingRequest.query JSON，FOL-01）。
type followupListFilter struct {
	ActivityId    uint32
	Keyword       string                            // 关键字（subject_no 模糊，DB 级预解析）
	Statuses      []folsubjectjourney.JourneyStatus // 旅程状态多选
	LastResults   []folsubjectjourney.LastFollowupResult
	EnterTimeFrom *time.Time
	EnterTimeTo   *time.Time
}

// parsedAppointment 已解析的预约字段（门店/时间/时间段）。
type parsedAppointment struct {
	storeId uint32
	time    time.Time
	slot    string
}

// subjectBrief 受试者签到简要（subject_no + wechat_user_id，名单 enrichment）。
type subjectBrief struct {
	subjectNo    string
	wechatUserId uint32
}

// ==================== 日志 ====================

// jsonOf 序列化为 JSON 字符串（接口入口日志，GLOBAL.md）。
func jsonOf(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

func pagingLog(req *paginationV1.PagingRequest) string     { return jsonOf(req) }
func visitReqLog(req *folV1.VisitRequest) string           { return jsonOf(req) }
func rescheduleReqLog(req *folV1.RescheduleRequest) string { return jsonOf(req) }
func terminateReqLog(req *folV1.TerminateRequest) string   { return jsonOf(req) }
func reopenReqLog(req *folV1.ReopenRequest) string         { return jsonOf(req) }

// ==================== 名单过滤解析 ====================

// extractFollowupListFilter 解析 PagingRequest.query JSON → 名单过滤条件（对齐 extractActivityListFilter 范式）。
func (s *FollowUpService) extractFollowupListFilter(req *paginationV1.PagingRequest) (*followupListFilter, *paginationV1.PagingRequest) {
	f := &followupListFilter{}
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return f, req
	}
	// activityId（兼容字符串/数值）
	f.ActivityId = popUint32(kv, "activityId")
	// 关键字（subject_no 模糊）
	if v, ok := kv["keyword"].(string); ok {
		f.Keyword = strings.TrimSpace(v)
		delete(kv, "keyword")
	}
	// 旅程状态多选
	if arr := toStringSlice(kv["status"]); len(arr) > 0 {
		for _, st := range arr {
			f.Statuses = append(f.Statuses, folsubjectjourney.JourneyStatus(st))
		}
		delete(kv, "status")
	}
	// 最近回访结果多选
	if arr := toStringSlice(kv["lastResult"]); len(arr) > 0 {
		for _, lr := range arr {
			f.LastResults = append(f.LastResults, folsubjectjourney.LastFollowupResult(lr))
		}
		delete(kv, "lastResult")
	}
	// 进入待回访时间区间（RFC3339）
	f.EnterTimeFrom = popTime(kv, "enterTimeFrom")
	f.EnterTimeTo = popTime(kv, "enterTimeTo")
	return f, rebuildPagingRequest(req, kv)
}

// resolveKeywordSubjectIds 关键字预解析为 subject_id 集合（DB 级 ILIKE，保证分页正确）。
func (s *FollowUpService) resolveKeywordSubjectIds(ctx context.Context, keyword string) ([]uint32, error) {
	if keyword == "" {
		return nil, nil
	}
	return s.subjectRepo.ListIDsBySubjectNoLike(ctx, keyword)
}

// toJourneyListFilter 服务过滤条件 → repo JourneyListFilter。
func (s *FollowUpService) toJourneyListFilter(f *followupListFilter, subjectIds []uint32) *data.JourneyListFilter {
	return &data.JourneyListFilter{
		ActivityId:      f.ActivityId,
		SubjectIds:      subjectIds,
		JourneyStatuses: f.Statuses,
		LastResults:     f.LastResults,
		EnterTimeFrom:   f.EnterTimeFrom,
		EnterTimeTo:     f.EnterTimeTo,
	}
}

// popUint32 从 query map 取 uint32（兼容字符串/数值），取出后删除。
func popUint32(kv map[string]any, key string) uint32 {
	defer delete(kv, key)
	if v, ok := kv[key].(string); ok {
		if id, err := strconv.ParseUint(v, 10, 32); err == nil {
			return uint32(id)
		}
	}
	if v, ok := kv[key].(float64); ok {
		return uint32(v)
	}
	return 0
}

// popTime 从 query map 取 RFC3339 时间，取出后删除。
func popTime(kv map[string]any, key string) *time.Time {
	v, ok := kv[key].(string)
	if !ok || v == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil
	}
	delete(kv, key)
	return &t
}

// toStringSlice 兼容逗号分隔串或 []any 数组（状态/结果多选）。
func toStringSlice(v any) []string {
	if s, ok := v.(string); ok && s != "" {
		return strings.Split(s, ",")
	}
	if arr, ok := v.([]any); ok {
		out := make([]string, 0, len(arr))
		for _, a := range arr {
			if s, ok := a.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// ==================== 名单 enrichment（批量 subject_no + 手机号）====================

// buildListItems 批量组装名单项（subject_no + 手机号脱敏，一次性 IN 禁逐条）。
func (s *FollowUpService) buildListItems(ctx context.Context, journeys []*folV1.SubjectJourney) ([]*folV1.SubjectJourneyListItem, error) {
	// 批量取受试者签到（subject_id → subject_no + wechat_user_id）
	subjects, err := s.subjectRepo.ListByIDs(ctx, collectSubjectIds(journeys))
	if err != nil {
		return nil, err
	}
	subjectMap := buildSubjectMap(subjects)
	// 批量取用户手机号（wechat_user_id → mobile，identity 域）
	mobileMap, err := s.resolveMobileMap(ctx, collectWechatUserIds(subjectMap))
	if err != nil {
		return nil, err
	}
	// 组装名单项
	items := make([]*folV1.SubjectJourneyListItem, 0, len(journeys))
	for _, j := range journeys {
		items = append(items, toListItem(j, subjectMap, mobileMap))
	}
	return items, nil
}

// resolveSubjectBrief 单条详情的 subject_no + 手机号（批量方法复用，避免单条查询）。
func (s *FollowUpService) resolveSubjectBrief(ctx context.Context, subjectId uint32) (string, string, error) {
	subjects, err := s.subjectRepo.ListByIDs(ctx, []uint32{subjectId})
	if err != nil {
		return "", "", err
	}
	if len(subjects) == 0 {
		return "", "", nil // 签到记录缺失，空展示不阻塞
	}
	sb := subjects[0]
	mobileMap, err := s.resolveMobileMap(ctx, []uint32{sb.WechatUserID})
	if err != nil {
		return "", "", err
	}
	return sb.SubjectNo, mobileMap[sb.WechatUserID], nil
}

// resolveAppointedStoreName 取预约门店名称（appointed_store_id→sto_stores.name；未预约/门店缺失返空，展示不阻塞）。
// 复用候选门店批量方法（一次 IN，禁逐条查询）。
func (s *FollowUpService) resolveAppointedStoreName(ctx context.Context, storeId uint32) (string, error) {
	// 未预约无门店 → 空（避免无谓查询）
	if storeId == 0 {
		return "", nil
	}
	// 复用 ActivityStoreRepo 批量取门店简要（一次 IN，仅存活记录）
	briefs, err := s.activityStoreRepo.GetStoreBriefsByIDs(ctx, []uint32{storeId})
	if err != nil {
		return "", err
	}
	// 命中即取名称；门店被删/异常缺失 → 空，不阻塞详情展示
	if b := briefs[storeId]; b != nil {
		return b.Name, nil
	}
	return "", nil
}

// resolveConclusion 取问卷结论（QUE 答卷 levelCode/levelName/advice/nextRoute，FOL-R24）。
// 按 subject_id→questionnaire_id→答卷；无签到/无问卷/无答卷 → nil，不阻塞详情。
func (s *FollowUpService) resolveConclusion(ctx context.Context, subjectId uint32) (*folV1.QuestionnaireConclusion, error) {
	// 取受试记录的 questionnaire_id（答卷按 subject+questionnaire 唯一）
	subjects, err := s.subjectRepo.ListByIDs(ctx, []uint32{subjectId})
	if err != nil {
		return nil, err
	}
	// 无签到记录/无问卷绑定 → 无结论
	if len(subjects) == 0 || subjects[0].QuestionnaireID == 0 {
		return nil, nil
	}
	// 取答卷（未命中返 nil,nil）
	answer, err := s.subjectAnswerRepo.GetBySubjectAndQuestionnaire(ctx, subjectId, subjects[0].QuestionnaireID)
	if err != nil {
		return nil, err
	}
	if answer == nil {
		return nil, nil
	}
	// 映射四字段（ent *string ↔ proto *string 直赋）
	return &folV1.QuestionnaireConclusion{
		LevelCode: answer.LevelCode,
		LevelName: answer.LevelName,
		Advice:    answer.Advice,
		NextRoute: answer.NextRoute,
	}, nil
}

// resolveMobileMap 批量 wechat_user_id → mobile（identity 域 ListUsersByIds，一次性 IN）。
func (s *FollowUpService) resolveMobileMap(ctx context.Context, userIds []uint32) (map[uint32]string, error) {
	out := make(map[uint32]string, len(userIds))
	if len(userIds) == 0 {
		return out, nil
	}
	users, err := s.userRepo.ListUsersByIds(ctx, userIds)
	if err != nil {
		s.log.Errorf("批量查询用户手机号失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query user mobiles failed")
	}
	for _, u := range users {
		// User.Id / User.Mobile 均 *T（微信手机号授权失败时 mobile 可能为空，展示空不阻塞）
		if u.Id != nil && u.Mobile != nil {
			out[*u.Id] = *u.Mobile
		}
	}
	return out, nil
}

// collectSubjectIds 从旅程 DTO 集去重收集 subject_id。
func collectSubjectIds(journeys []*folV1.SubjectJourney) []uint32 {
	seen := make(map[uint32]struct{}, len(journeys))
	ids := make([]uint32, 0, len(journeys))
	for _, j := range journeys {
		if j.SubjectId == nil {
			continue
		}
		if _, ok := seen[*j.SubjectId]; ok {
			continue
		}
		seen[*j.SubjectId] = struct{}{}
		ids = append(ids, *j.SubjectId)
	}
	return ids
}

// buildSubjectMap ent.Subject 集合 → subject_id 简要 map。
func buildSubjectMap(subjects ent.Subjects) map[uint32]*subjectBrief {
	m := make(map[uint32]*subjectBrief, len(subjects))
	for _, s := range subjects {
		m[s.ID] = &subjectBrief{subjectNo: s.SubjectNo, wechatUserId: s.WechatUserID}
	}
	return m
}

// collectWechatUserIds 从 subject 简要 map 去重收集 wechat_user_id。
func collectWechatUserIds(m map[uint32]*subjectBrief) []uint32 {
	seen := make(map[uint32]struct{}, len(m))
	ids := make([]uint32, 0, len(m))
	for _, sb := range m {
		if sb == nil || sb.wechatUserId == 0 {
			continue
		}
		if _, ok := seen[sb.wechatUserId]; ok {
			continue
		}
		seen[sb.wechatUserId] = struct{}{}
		ids = append(ids, sb.wechatUserId)
	}
	return ids
}

// toListItem 单条旅程 → 名单项（含 subject_no + 手机号脱敏）。
func toListItem(j *folV1.SubjectJourney, subjectMap map[uint32]*subjectBrief, mobileMap map[uint32]string) *folV1.SubjectJourneyListItem {
	item := &folV1.SubjectJourneyListItem{
		SubjectRecordId:        j.Id,
		JourneyStatus:          j.JourneyStatus,
		EndReason:              j.EndReason,
		LastFollowupResult:     j.LastFollowupResult,
		LastFollowupAt:         j.LastFollowupAt,
		EnterPendingFollowupAt: j.EnterPendingFollowupAt,
	}
	// subject_no + 手机号（经 subject_id → subject → wechat_user_id → mobile）
	if j.SubjectId != nil {
		if sb := subjectMap[*j.SubjectId]; sb != nil {
			item.SubjectNo = trans.Ptr(sb.subjectNo)
			item.Phone = trans.Ptr(maskPhone(mobileMap[sb.wechatUserId]))
		}
	}
	return item
}

// computeWritable 可回访操作标记（VERIFIED/PURCHASED 终态不可操作）。
func (s *FollowUpService) computeWritable(status folsubjectjourney.JourneyStatus) bool {
	if status == folsubjectjourney.JourneyStatusVerified || status == folsubjectjourney.JourneyStatusPurchased {
		return false
	}
	return true
}

// ==================== 状态校验（assert*）====================

// assertPendingFollowup 校验 PENDING_FOLLOWUP + 乐观锁（FOL-R05）。
func (s *FollowUpService) assertPendingFollowup(ctx context.Context, id, version uint32) (*ent.FolSubjectJourney, error) {
	journey, err := s.journeyRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if journey.JourneyStatus != folsubjectjourney.JourneyStatusPendingFollowup {
		return nil, adminV1.ErrorBadRequest("该受试者不在待回访状态")
	}
	if journey.Version != version {
		return nil, adminV1.ErrorBadRequest("数据已被他人修改，请刷新后重试")
	}
	return journey, nil
}

// assertAppointed 校验 APPOINTED + 乐观锁（FOL-R12/R14）。
func (s *FollowUpService) assertAppointed(ctx context.Context, id, version uint32) (*ent.FolSubjectJourney, error) {
	journey, err := s.journeyRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if journey.JourneyStatus != folsubjectjourney.JourneyStatusAppointed {
		return nil, adminV1.ErrorBadRequest("仅已预约记录可改期/终止")
	}
	if journey.Version != version {
		return nil, adminV1.ErrorBadRequest("数据已被他人修改，请刷新后重试")
	}
	return journey, nil
}

// assertReopenable 校验 ENDED + end_reason∈{REJECT_VISIT,TERMINATED} + 乐观锁（FOL-R15）。
func (s *FollowUpService) assertReopenable(ctx context.Context, id, version uint32) (*ent.FolSubjectJourney, error) {
	journey, err := s.journeyRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if journey.JourneyStatus != folsubjectjourney.JourneyStatusEnded {
		return nil, adminV1.ErrorBadRequest("仅已结束记录可重新打开")
	}
	if !isFolOwnedEndReason(journey.EndReason) {
		return nil, adminV1.ErrorBadRequest("该记录不可由回访模块重新打开")
	}
	if journey.Version != version {
		return nil, adminV1.ErrorBadRequest("数据已被他人修改，请刷新后重试")
	}
	return journey, nil
}

// isFolOwnedEndReason end_reason 是否 FOL 自产（仅 REJECT_VISIT/TERMINATED 可由回访模块重开）。
func isFolOwnedEndReason(r *folsubjectjourney.EndReason) bool {
	if r == nil {
		return false
	}
	return *r == folsubjectjourney.EndReasonRejectVisit || *r == folsubjectjourney.EndReasonTerminated
}

// ==================== 预约字段校验 ====================

// assertStoreInActivity 校验门店∈活动协办门店列表（FOL-04 约束；预约/改期复用，批量取候选禁逐条）。
func (s *FollowUpService) assertStoreInActivity(ctx context.Context, activityId, storeId uint32) error {
	storeIds, err := s.activityStoreRepo.ListStoreIDsByActivity(ctx, activityId)
	if err != nil {
		return err
	}
	if !containsUint32(storeIds, storeId) {
		return adminV1.ErrorBadRequest("预约门店不在协办门店列表")
	}
	return nil
}

// validateAndParseAppointment 校验预约字段必填 + 门店∈协办门店启用态（FOL-R28/35）。
func (s *FollowUpService) validateAndParseAppointment(ctx context.Context, req *folV1.VisitRequest, activityId uint32) (parsedAppointment, error) {
	// 必填校验（意愿=愿意时门店/时间/时间段三者必填）
	if req.GetAppointedStoreId() == 0 || req.GetAppointmentTime() == nil || req.GetAppointmentSlot() == "" {
		return parsedAppointment{}, adminV1.ErrorBadRequest("预约门店/时间/时间段必填")
	}
	// 门店 ∈ 协办门店（复用 assertStoreInActivity，禁逐条）
	if err := s.assertStoreInActivity(ctx, activityId, req.GetAppointedStoreId()); err != nil {
		return parsedAppointment{}, err
	}
	return parsedAppointment{
		storeId: req.GetAppointedStoreId(),
		time:    req.GetAppointmentTime().AsTime(),
		slot:    req.GetAppointmentSlot(),
	}, nil
}

// applyRescheduleMask 按 updateMask 白名单应用改期字段（保留未改字段，FOL-R12）。
func (s *FollowUpService) applyRescheduleMask(req *folV1.RescheduleRequest, journey *ent.FolSubjectJourney) parsedAppointment {
	// 默认保留原预约值
	appt := parsedAppointment{
		storeId: derefU32(journey.AppointedStoreID),
		slot:    derefStr(journey.AppointmentSlot),
	}
	if journey.AppointmentTime != nil {
		appt.time = *journey.AppointmentTime
	}
	// mask 白名单覆盖（paths∈{appointedStoreId,appointmentTime,appointmentSlot}）
	for _, p := range req.GetUpdateMask().GetPaths() {
		switch p {
		case "appointedStoreId":
			if req.AppointedStoreId != nil {
				appt.storeId = *req.AppointedStoreId
			}
		case "appointmentTime":
			if req.AppointmentTime != nil {
				appt.time = req.AppointmentTime.AsTime()
			}
		case "appointmentSlot":
			if req.AppointmentSlot != nil {
				appt.slot = *req.AppointmentSlot
			}
		}
	}
	return appt
}

// ==================== 留痕 DTO 构造 ====================

// buildWillingFollowUp 愿意到店留痕（result_type=WILLING + 预约信息）。
func (s *FollowUpService) buildWillingFollowUp(req *folV1.VisitRequest, journey *ent.FolSubjectJourney, operatorId uint32) *folV1.FollowUp {
	return &folV1.FollowUp{
		SubjectRecordId:  trans.Ptr(journey.ID),
		ActivityId:       trans.Ptr(journey.ActivityID),
		ResultType:       trans.Ptr(folV1.FollowUp_WILLING),
		WillingToVisit:   trans.Ptr(folV1.SubjectJourney_WILLING_VISIT),
		AppointedStoreId: req.AppointedStoreId,
		AppointmentTime:  req.AppointmentTime,
		AppointmentSlot:  req.AppointmentSlot,
		OperatedBy:       trans.Ptr(operatorId),
		OperatedAt:       timestamppb.Now(),
	}
}

// buildUnwillingFollowUp 不愿到店留痕（result_type=UNWILLING）。
func (s *FollowUpService) buildUnwillingFollowUp(journey *ent.FolSubjectJourney, operatorId uint32) *folV1.FollowUp {
	return &folV1.FollowUp{
		SubjectRecordId: trans.Ptr(journey.ID),
		ActivityId:      trans.Ptr(journey.ActivityID),
		ResultType:      trans.Ptr(folV1.FollowUp_UNWILLING),
		WillingToVisit:  trans.Ptr(folV1.SubjectJourney_UNWILLING_VISIT),
		OperatedBy:      trans.Ptr(operatorId),
		OperatedAt:      timestamppb.Now(),
	}
}

// buildRescheduleFollowUp 改期留痕（result_type=RESCHEDULE + 改期前后值）。
func (s *FollowUpService) buildRescheduleFollowUp(journey *ent.FolSubjectJourney, appt parsedAppointment, operatorId uint32) *folV1.FollowUp {
	dto := &folV1.FollowUp{
		SubjectRecordId:  trans.Ptr(journey.ID),
		ActivityId:       trans.Ptr(journey.ActivityID),
		ResultType:       trans.Ptr(folV1.FollowUp_RESCHEDULE),
		AppointedStoreId: trans.Ptr(appt.storeId),
		AppointmentTime:  timestamppb.New(appt.time),
		AppointmentSlot:  trans.Ptr(appt.slot),
		OperatedBy:       trans.Ptr(operatorId),
		OperatedAt:       timestamppb.Now(),
	}
	attachPreviousAppointment(dto, journey) // 改期前值留痕
	return dto
}

// attachPreviousAppointment 附带改期前预约字段（previous_*）。
func attachPreviousAppointment(dto *folV1.FollowUp, journey *ent.FolSubjectJourney) {
	if journey.AppointedStoreID != nil {
		dto.PreviousStoreId = trans.Ptr(*journey.AppointedStoreID)
	}
	if journey.AppointmentTime != nil {
		dto.PreviousAppointmentTime = timestamppb.New(*journey.AppointmentTime)
	}
	if journey.AppointmentSlot != nil {
		dto.PreviousSlot = trans.Ptr(*journey.AppointmentSlot)
	}
}

// buildTerminateFollowUp 终止留痕（result_type=TERMINATE + 终止原因/备注）。
func (s *FollowUpService) buildTerminateFollowUp(req *folV1.TerminateRequest, journey *ent.FolSubjectJourney, operatorId uint32) *folV1.FollowUp {
	return &folV1.FollowUp{
		SubjectRecordId: trans.Ptr(journey.ID),
		ActivityId:      trans.Ptr(journey.ActivityID),
		ResultType:      trans.Ptr(folV1.FollowUp_TERMINATE),
		TerminateReason: trans.Ptr(req.GetTerminateReason()),
		Remark:          req.Remark,
		OperatedBy:      trans.Ptr(operatorId),
		OperatedAt:      timestamppb.Now(),
	}
}

// buildReopenFollowUp 重开留痕（result_type=REOPEN + 重开原因/目标状态）。
func (s *FollowUpService) buildReopenFollowUp(req *folV1.ReopenRequest, journey *ent.FolSubjectJourney, restoreTo folsubjectjourney.JourneyStatus, operatorId uint32) *folV1.FollowUp {
	return &folV1.FollowUp{
		SubjectRecordId: trans.Ptr(journey.ID),
		ActivityId:      trans.Ptr(journey.ActivityID),
		ResultType:      trans.Ptr(folV1.FollowUp_REOPEN),
		ReopenReason:    trans.Ptr(req.GetReopenReason()),
		RestoreTo:       trans.Ptr(mapRestoreToToProto(restoreTo)),
		OperatedBy:      trans.Ptr(operatorId),
		OperatedAt:      timestamppb.Now(),
	}
}

// ==================== 重开目标状态算法（FOL-R15）====================

// resolveRestoreTo 重开目标状态：前端显式 restoreTo 覆盖；否则倒序回溯定位最后 WILLING/UNWILLING。
func (s *FollowUpService) resolveRestoreTo(ctx context.Context, journey *ent.FolSubjectJourney, restoreTo *folV1.FollowUp_RestoreTo) (folsubjectjourney.JourneyStatus, error) {
	// 前端显式目标（改意愿场景带 PENDING_FOLLOWUP）
	if restoreTo != nil {
		return mapRestoreToToEnt(*restoreTo), nil
	}
	// 倒序回溯 follow_up，跳过 REOPEN/TERMINATE/RESCHEDULE，定位最后 WILLING/UNWILLING
	followUps, err := s.followUpRepo.ListBySubjectRecordId(ctx, journey.ID)
	if err != nil {
		return "", err
	}
	for _, fu := range followUps {
		rt := fu.GetResultType()
		if rt == folV1.FollowUp_REOPEN || rt == folV1.FollowUp_TERMINATE || rt == folV1.FollowUp_RESCHEDULE {
			continue
		}
		if rt == folV1.FollowUp_WILLING {
			return folsubjectjourney.JourneyStatusAppointed, nil
		}
		return folsubjectjourney.JourneyStatusPendingFollowup, nil // UNWILLING/其他 → 待回访
	}
	// 无可回溯动作 → 默认待回访
	return folsubjectjourney.JourneyStatusPendingFollowup, nil
}

// mapRestoreToToEnt proto RestoreTo → ent JourneyStatus。
func mapRestoreToToEnt(r folV1.FollowUp_RestoreTo) folsubjectjourney.JourneyStatus {
	if r == folV1.FollowUp_RESTORE_APPOINTED {
		return folsubjectjourney.JourneyStatusAppointed
	}
	return folsubjectjourney.JourneyStatusPendingFollowup
}

// mapRestoreToToProto ent JourneyStatus → proto RestoreTo（留痕记录目标态）。
func mapRestoreToToProto(s folsubjectjourney.JourneyStatus) folV1.FollowUp_RestoreTo {
	if s == folsubjectjourney.JourneyStatusAppointed {
		return folV1.FollowUp_RESTORE_APPOINTED
	}
	return folV1.FollowUp_RESTORE_PENDING_FOLLOWUP
}

// mapVerifyCodeStatusToProto ent VerifyCodeStatus → proto VerifyCodeStatus（按名映射，去前缀后枚举值干净 NONE/ACTIVE/INACTIVE/VERIFIED）。
func mapVerifyCodeStatusToProto(s folsubjectjourney.VerifyCodeStatus) folV1.VerifyCodeStatus {
	switch s {
	case folsubjectjourney.VerifyCodeStatusActive:
		return folV1.VerifyCodeStatus_ACTIVE
	case folsubjectjourney.VerifyCodeStatusInactive:
		return folV1.VerifyCodeStatus_INACTIVE
	case folsubjectjourney.VerifyCodeStatusVerified:
		return folV1.VerifyCodeStatus_VERIFIED
	}
	return folV1.VerifyCodeStatus_NONE
}

// ==================== 通用小工具 ====================

// operatorUserId 从 ctx 取操作人用户 ID（上游写入方法复用）。
func operatorUserId(ctx context.Context) uint32 {
	op, err := auth.FromContext(ctx)
	if err != nil || op == nil {
		return 0
	}
	return op.UserId
}

// maskPhone 手机号脱敏统一由 dat_subject_helpers.go 提供（DAT 版：空→空、11 位→掩中间四位、
// 非 11 位异形→*** 防脏数据泄露；DRY，本文件不再重复定义）。

func containsUint32(ids []uint32, id uint32) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func derefStr(p *string) string {
	if p != nil {
		return *p
	}
	return ""
}

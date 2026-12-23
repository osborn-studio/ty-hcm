package service

import (
	"context"

	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/types/known/emptypb"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"

	"go-wind-admin/pkg/middleware/auth"
)

// ListActivityStores 协办门店列表（PRD 接口 8；含门店简要 name/code/status，批量 enrich）
func (s *ActivityService) ListActivityStores(ctx context.Context, req *actV1.ListActivityStoresRequest) (*actV1.ListActivityStoresResponse, error) {
	s.log.Infof("【活动管理-协办门店列表】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 关联记录
	rows, err := s.storeRepo.ListByActivity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 批量取门店简要（一次 IN，禁逐条）
	storeIds := make([]uint32, 0, len(rows))
	for _, r := range rows {
		storeIds = append(storeIds, r.StoreID)
	}
	briefs, err := s.storeRepo.GetStoreBriefsByIDs(ctx, storeIds)
	if err != nil {
		return nil, err
	}
	// 组装响应（关联 + 门店简要）
	items := make([]*actV1.ActivityStore, 0, len(rows))
	for _, row := range rows {
		as := &actV1.ActivityStore{
			Id:         trans.Ptr(row.ID),
			ActivityId: trans.Ptr(row.ActivityID),
			StoreId:    trans.Ptr(row.StoreID),
			AddedBy:    row.AddedBy,
			AddedAt:    timeToTimestamppb(row.AddedAt),
		}
		// 回填门店简要
		if b, ok := briefs[row.StoreID]; ok {
			as.StoreName = trans.Ptr(b.Name)
			as.StoreCode = trans.Ptr(b.Code)
			as.StoreStatus = trans.Ptr(b.Status)
		}
		items = append(items, as)
	}
	return &actV1.ListActivityStoresResponse{Items: items}, nil
}

// AddActivityStores 新增协办门店（PRD 接口 9；原子批量，草稿/已发布均可增，ACT-R30）
func (s *ActivityService) AddActivityStores(ctx context.Context, req *actV1.AddActivityStoresRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-新增协办门店】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 || len(req.GetStoreIds()) == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.storeRepo.BatchAddIfEnabled(ctx, req.GetId(), req.GetStoreIds(), operator.GetUserId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// RemoveActivityStore 移除协办门店（PRD 接口 10；仅草稿态可移除，ACT-R30）
func (s *ActivityService) RemoveActivityStore(ctx context.Context, req *actV1.RemoveActivityStoreRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-移除协办门店】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 || req.GetStoreId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 草稿态守卫：已发布后不可移除
	a, err := s.activityRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if a.Status != "DRAFT" {
		return nil, adminV1.ErrorBadRequest("活动发布后协办门店不可移除，仅可新增")
	}
	if err = s.storeRepo.Remove(ctx, req.GetId(), req.GetStoreId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// ActivityContext 活动上下文（survey 数据源返回结构，闭合 238698 TODO-02；survey 按 status 判定 enabled）
type ActivityContext struct {
	Code            string // 活动编码 ^ACT-\d{8}-\d{2,3}$（签到幂等键 subject.activity_code 来源，PRD §7.4 映射表）
	Id              uint32
	Name            string
	QuestionnaireId uint32
	TenantId        uint32
	PlaceName       string
	Address         string
	Status          string // DRAFT/PUBLISHED/IN_PROGRESS/ENDED/CLOSED
}

// BuildActivityLocation 拼活动地点展示串：placeName 优先，缺省回退 address，皆空返 ""（PRD §7.4）。
// C 端 survey 与 DAT 场次装饰共用同一口径（红线：相同逻辑禁止复制粘贴）。
func BuildActivityLocation(placeName, address string) string {
	// 地点名称优先（展示口径以 placeName 为准）
	if placeName != "" {
		return placeName
	}
	// 无地点名称则回退详细地址
	return address
}

// ResolveActivityContext 按 activityCode 解析活动上下文（survey 数据源能力；PRD §7.4）
// survey 切源后调用本方法替换 survey.yaml mock；enabled = Status∈{PUBLISHED,IN_PROGRESS} 由 survey 判定。
func (s *ActivityService) ResolveActivityContext(ctx context.Context, code string) (*ActivityContext, error) {
	a, err := s.activityRepo.ResolveByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return &ActivityContext{
		Code:            ptrToString(a.Code),
		Id:              a.ID,
		Name:            ptrToString(a.Name),
		QuestionnaireId: derefU32(a.QuestionnaireID),
		TenantId:        derefU32(a.TenantID),
		PlaceName:       ptrToString(a.PlaceName),
		Address:         ptrToString(a.Address),
		Status:          string(a.Status),
	}, nil
}

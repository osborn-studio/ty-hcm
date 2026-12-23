// Package mobile 提供 C 端小程序的 mobile-server 服务实现。
// store_service.go 实现门店列表与详情查询服务。
package mobile

import (
	"context"
	"sort"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
	entCrud "github.com/tx7do/go-crud/entgo"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entstore "go-wind-admin/app/admin/service/internal/data/ent/store"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	"go-wind-admin/app/admin/service/internal/pkg/geo"
	"go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
)

// StoreService 门店信息查询服务。
// 提供门店列表（ListStores，支持距离排序）和门店详情（GetStore）两个端点。
// RecordStoreVisit 记录用户到店行为（写入旅程表 arrived_at）。
type StoreService struct {
	mobileV1.UnimplementedMobileStoreServer // Kratos 注册接口
	log         *log.Helper
	entClient   *entCrud.EntClient[*ent.Client]
	subjectRepo *data.SubjectRepo           // wechat_user_id → subject_ids
	journeyRepo *data.FolSubjectJourneyRepo // 旅程到店写入
}

// NewStoreService 创建 StoreService 实例。
func NewStoreService(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
	subjectRepo *data.SubjectRepo,
	journeyRepo *data.FolSubjectJourneyRepo,
) *StoreService {
	return &StoreService{
		log:         ctx.NewLoggerHelper("store/service/mobile-service"),
		entClient:   entClient,
		subjectRepo: subjectRepo,
		journeyRepo: journeyRepo,
	}
}

// withViewer 注入 SystemViewer 上下文，绕过 TenantPrivacy 策略。
func (s *StoreService) withViewer(ctx context.Context) context.Context {
	return viewer.NewSystemViewerContext(ctx)
}

// ListStores 查询启用门店列表，可选按距离排序。
// 当请求携带有效 latitude+longitude 时，按距离升序排序并返回 distance 字段。
func (s *StoreService) ListStores(
	ctx context.Context,
	req *mobileV1.ListStoresRequest,
) (*mobileV1.ListStoresResponse, error) {
	// 入口日志
	s.log.Infof("【store-ListStores】请求=%s", req.String())

	// 参数校验：limit 默认 20 上限 50
	limit := int(clampLimit(req.GetLimit()))

	// 检查坐标是否成对有效
	hasCoord := isValidCoord(req.GetLatitude(), req.GetLongitude())

	// 需要 JWT（公开信息但需登录）
	_, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}

	// 注入 SystemViewer
	ctx = s.withViewer(ctx)
	client := s.entClient.Client()

	// 查询启用门店（过滤软删除 + 停用）
	stores, err := client.Store.Query().
		Where(
			entstore.StatusEQ(entstore.StatusEnabled),
			entstore.DeletedTokenEQ(0),
		).
		Limit(limit).
		All(ctx)
	if err != nil {
		s.log.Errorf("【store-ListStores】查询失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query stores failed")
	}

	// 组装 StoreInfo 列表
	infos := make([]*mobileV1.StoreInfo, 0, len(stores))
	for _, st := range stores {
		info := s.assembleStoreInfo(st)

		// 若有有效坐标，计算距离
		if hasCoord {
			if st.Latitude != nil && st.Longitude != nil {
				info.Distance = geo.Distance(
					req.GetLongitude(), req.GetLatitude(),
					*st.Longitude, *st.Latitude,
				)
			}
		}

		infos = append(infos, info)
	}

	// 按距离排序（有坐标时）
	if hasCoord {
		s.sortByDistance(infos)
	}

	return &mobileV1.ListStoresResponse{
		Stores: infos,
	}, nil
}

// GetStore 查询单个门店详情。
func (s *StoreService) GetStore(
	ctx context.Context,
	req *mobileV1.GetStoreRequest,
) (*mobileV1.GetStoreResponse, error) {
	// 入口日志
	s.log.Infof("【store-GetStore】请求=%s", req.String())

	// 参数校验
	if req.GetStoreId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid store_id")
	}

	// 需要 JWT
	_, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}

	// 注入 SystemViewer
	ctx = s.withViewer(ctx)
	client := s.entClient.Client()

	// 查询门店（必须启用 + 未删除）
	store, err := client.Store.Query().
		Where(
			entstore.IDEQ(req.GetStoreId()),
			entstore.StatusEQ(entstore.StatusEnabled),
			entstore.DeletedTokenEQ(0),
		).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, mobileV1.ErrorNotFound("store not found")
		}
		s.log.Errorf("【store-GetStore】查询失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query store failed")
	}

	info := s.assembleStoreInfo(store)
	return &mobileV1.GetStoreResponse{
		Store: info,
	}, nil
}

// RecordStoreVisit 记录到店（用户扫门店码后调用）。
// 流程：JWT 取 wechat_user_id → subjects → 找 APPOINTED 旅程 → 事务内写 arrived_at + arrived_store_id。
// 幂等：已到店返回 success（不报错）。无 APPOINTED 旅程时仍返回 success（日志 warn）。
func (s *StoreService) RecordStoreVisit(
	ctx context.Context,
	req *mobileV1.RecordStoreVisitRequest,
) (*mobileV1.RecordStoreVisitResponse, error) {
	// 入口日志
	s.log.Infof("【store-RecordStoreVisit】请求=%s", req.String())

	// 参数校验
	if req.GetStoreId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid store_id")
	}

	// 需要 JWT（获取用户身份）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	s.log.Infof("【store-RecordStoreVisit】userId=%d, storeId=%d", operator.UserId, req.GetStoreId())

	// 注入 SystemViewer
	ctx = s.withViewer(ctx)
	client := s.entClient.Client()

	// 验证门店存在且启用
	_, err = client.Store.Query().
		Where(
			entstore.IDEQ(req.GetStoreId()),
			entstore.StatusEQ(entstore.StatusEnabled),
			entstore.DeletedTokenEQ(0),
		).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, mobileV1.ErrorNotFound("store not found")
		}
		s.log.Errorf("【store-RecordStoreVisit】查询失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query store failed")
	}

	// wechat_user_id → subject_ids
	subjectIds, err := s.subjectRepo.ListIDsByWechatUserID(ctx, operator.UserId)
	if err != nil {
		s.log.Errorf("【store-RecordStoreVisit】查签到记录失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query subjects failed")
	}
	if len(subjectIds) == 0 {
		s.log.Warnf("【store-RecordStoreVisit】用户无签到记录 userId=%d", operator.UserId)
		return &mobileV1.RecordStoreVisitResponse{Success: true, Message: "到店记录成功（无关联旅程）"}, nil
	}

	// 找 APPOINTED 旅程（优先匹配预约门店，避免多 subject 错乱）
	journey, err := s.journeyRepo.FindFirstBySubjectIdsStatusAndStore(ctx, subjectIds, folsubjectjourney.JourneyStatusAppointed, req.GetStoreId())
	if err != nil {
		return nil, err
	}
	if journey == nil {
		s.log.Warnf("【store-RecordStoreVisit】无 APPOINTED 旅程 userId=%d", operator.UserId)
		return &mobileV1.RecordStoreVisitResponse{Success: true, Message: "到店记录成功（无预约旅程）"}, nil
	}

	// 事务内写到店（幂等：已到店返回 success）
	tx, err := client.Tx(ctx)
	if err != nil {
		s.log.Errorf("【store-RecordStoreVisit】开启事务失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("begin tx failed")
	}
	arrived, err := s.journeyRepo.MarkArrivedInTx(ctx, tx, journey.ID, req.GetStoreId())
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		s.log.Errorf("【store-RecordStoreVisit】提交事务失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("commit tx failed")
	}

	if arrived {
		s.log.Infof("【store-RecordStoreVisit】到店成功 journeyId=%d storeId=%d", journey.ID, req.GetStoreId())
	} else {
		s.log.Infof("【store-RecordStoreVisit】已到店（幂等） journeyId=%d", journey.ID)
	}

	return &mobileV1.RecordStoreVisitResponse{
		Success: true,
		Message: "到店记录成功",
	}, nil
}

// ============ 内部辅助方法 ============

// assembleStoreInfo 将 ent.Store 组装为 StoreInfo proto message。
func (s *StoreService) assembleStoreInfo(st *ent.Store) *mobileV1.StoreInfo {
	info := &mobileV1.StoreInfo{
		StoreId:              st.ID,
		Name:                 derefStr(st.Name),
		Code:                 derefStr(st.Code),
		Address:              derefStr(st.Address),
		Province:             derefStr(st.Province),
		City:                 derefStr(st.City),
		District:             derefStr(st.District),
		Phone:                derefStr(st.Phone),
		CustomerServiceQrUrl: derefStr(st.CustomerServiceQrURL),
		Status:               derefStoreStatus(st.Status),
	}

	// 经纬度（可能为 nil）
	if st.Latitude != nil {
		info.Latitude = *st.Latitude
	}
	if st.Longitude != nil {
		info.Longitude = *st.Longitude
	}

	return info
}

// sortByDistance 按距离升序排序门店列表。
// 无距离（distance=0 且无坐标）的门店排在末尾。
func (s *StoreService) sortByDistance(infos []*mobileV1.StoreInfo) {
	sort.SliceStable(infos, func(i, j int) bool {
		di, dj := infos[i].Distance, infos[j].Distance

		// 无坐标的门店（distance=0 且 lat/lng 均为 0）排末尾
		iHasCoord := infos[i].Latitude != 0 || infos[i].Longitude != 0
		jHasCoord := infos[j].Latitude != 0 || infos[j].Longitude != 0

		if !iHasCoord && jHasCoord {
			return false
		}
		if iHasCoord && !jHasCoord {
			return true
		}
		if !iHasCoord && !jHasCoord {
			return false
		}

		// 两者都有坐标，按距离升序
		return di < dj
	})
}

// isValidCoord 检查经纬度是否成对有效。
func isValidCoord(lat, lng float64) bool {
	// 两个都为 0 视为未传坐标
	if lat == 0 && lng == 0 {
		return false
	}
	// 合法范围检查
	return lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

// derefStoreStatus 安全解引用 store.Status 指针。
func derefStoreStatus(s *entstore.Status) string {
	if s == nil {
		return ""
	}
	return string(*s)
}

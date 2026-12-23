package service

import (
	"context"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/pkg/middleware/auth"
)

// updatableCouponFields 优惠券可经 updateMask 更新的字段白名单（与 applyUpdateFields 对齐，ACT-R50/P1-9）。
// 修复前误用门店字段白名单 updatableStoreFields，致 benefitDesc/validityType 等券字段一律被拒。
var updatableCouponFields = map[string]bool{
	"name": true, "benefitDesc": true, "validityType": true,
	"validUntil": true, "validDays": true, "issueLimit": true,
}

// ListCoupons 优惠券列表（M2，PRD 接口 13）
func (s *ActivityService) ListCoupons(ctx context.Context, req *actV1.ListActivityCouponsRequest) (*actV1.ListActivityCouponsResponse, error) {
	s.log.Infof("【活动管理-优惠券列表】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	items, err := s.couponRepo.ListByActivity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return &actV1.ListActivityCouponsResponse{Items: items}, nil
}

// CreateCoupon 新建优惠券（M2，PRD 接口 14；券名同活动内唯一 ACT-R51，交叉校验 ACT-R50）
func (s *ActivityService) CreateCoupon(ctx context.Context, req *actV1.CreateActivityCouponRequest) (*actV1.CreateActivityCouponResponse, error) {
	s.log.Infof("【活动管理-新建优惠券】请求=%s", protoJson(req))
	if req == nil || req.Data == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 交叉校验（ACT-R50）
	if err := validateCoupon(req.Data); err != nil {
		return nil, err
	}
	// 活动存在性 + 归属 + 状态校验（P1-4：防在不存在/他租户/已结束活动上建券）
	activity, err := s.activityRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 终态活动不可再配券
	if activity.Status == "ENDED" || activity.Status == "CLOSED" {
		return nil, adminV1.ErrorBadRequest("活动已结束，不可新增优惠券")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	id, err := s.couponRepo.Create(ctx, &data.CouponCreateParams{
		ActivityId: req.GetId(), Data: req.Data,
		OperatorId: operator.GetUserId(), TenantId: operator.GetTenantId(),
	})
	if err != nil {
		return nil, err
	}
	return &actV1.CreateActivityCouponResponse{Id: id}, nil
}

// UpdateCoupon 编辑优惠券（M2，PRD 接口 15；updateMask + version 乐观锁）
func (s *ActivityService) UpdateCoupon(ctx context.Context, req *actV1.UpdateActivityCouponRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-编辑优惠券】请求=%s", protoJson(req))
	if req == nil || req.Data == nil || req.GetId() == 0 || req.GetCouponId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// P1-9：优惠券编辑走券字段白名单（此前误用门店白名单致核心字段全被拒）
	paths, err := normalizeUpdateMaskWith(req.GetUpdateMask().GetPaths(), updatableCouponFields, "", "")
	if err != nil {
		return nil, err
	}
	// 涉及有效期字段时重做交叉校验
	if maskTouchesCouponValidity(paths) {
		if err = validateCoupon(req.Data); err != nil {
			return nil, err
		}
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// P1-4：ActivityId 传入 repo，写侧 WHERE 绑定券归属活动，杜绝跨活动改券
	if err = s.couponRepo.Update(ctx, &data.CouponUpdateParams{
		Id: req.GetCouponId(), ActivityId: req.GetId(), Data: req.Data, MaskPaths: paths,
		Version: req.GetVersion(), OperatorId: operator.GetUserId(),
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// DeleteCoupon 删除优惠券（M2，PRD 接口 16；逻辑删除，不回收已发放 ACT-R54）
func (s *ActivityService) DeleteCoupon(ctx context.Context, req *actV1.DeleteActivityCouponRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-删除优惠券】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 || req.GetCouponId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// P1-4：传入 ActivityId，删除 WHERE 绑定券归属活动，杜绝跨活动删券
	if err = s.couponRepo.Delete(ctx, req.GetCouponId(), req.GetId(), operator.GetUserId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// validateCoupon 优惠券交叉校验（ACT-R50）：有效期二选一 + 各类型字段约束
func validateCoupon(d *actV1.ActivityCoupon) error {
	vt := d.GetValidityType()
	hasUntil := d.GetValidUntil() != nil
	hasDays := d.GetValidDays() != 0 // optional uint32，0 视为未设置
	// 二者同时非空 -> 冲突
	if hasUntil && hasDays {
		return adminV1.ErrorBadRequest("有效期类型只能二选一")
	}
	switch vt {
	case actV1.ActivityCoupon_FIXED_DATE:
		if !hasUntil {
			return adminV1.ErrorBadRequest("固定截止日期必填")
		}
		// 不得早于今天
		if d.GetValidUntil().AsTime().Before(time.Now()) {
			return adminV1.ErrorBadRequest("固定截止日期不得早于今天")
		}
	case actV1.ActivityCoupon_RELATIVE_DAYS:
		if !hasDays || d.GetValidDays() < 1 || d.GetValidDays() > 365 {
			return adminV1.ErrorBadRequest("领取后N天须在1~365之间")
		}
	default:
		return adminV1.ErrorBadRequest("无效的有效期类型")
	}
	return nil
}

// maskTouchesCouponValidity 判断 mask 是否触及有效期相关字段（触发交叉校验）
func maskTouchesCouponValidity(paths []string) bool {
	for _, p := range paths {
		switch p {
		case "validityType", "validUntil", "validDays":
			return true
		}
	}
	return false
}

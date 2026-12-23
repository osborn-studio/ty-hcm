package service

import (
	"context"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
)

// GetSubjectTestItems 获取受试记录所在场次的可录检测条目定义（计划 203834 任务 0013）。
//
// 医生端录入页据此动态渲染表单：条目 ID 与 combo_id 均由服务端解析下发，
// 前端不得自造——历史缺陷正源于此（耳镜页硬编码表单，itemId/comboId 恒 0，保存必被拒）。
func (s *DoctorService) GetSubjectTestItems(
	ctx context.Context, req *screeningV1.GetSubjectTestItemsRequest,
) (*screeningV1.GetSubjectTestItemsResponse, error) {
	s.log.WithContext(ctx).Infof("【医生端-场次条目定义】请求=%+v", req)
	if req == nil || req.GetSubjectId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	comboID, err := s.resolveSubjectComboID(ctx, req.GetSubjectId())
	if err != nil {
		return nil, err
	}
	// 场次未绑定组合：返回空态而非报错，由前端引导先完成组合绑定
	if comboID == 0 {
		return &screeningV1.GetSubjectTestItemsResponse{}, nil
	}
	return s.buildSubjectTestItems(ctx, comboID, req.GetTypeCode())
}

// resolveSubjectComboID 解析受试记录所属场次绑定的测试组合 ID（0=未绑定）。
// 跨租户不可见由 ent TenantPrivacy 自动注入保证，此处不再手工拼租户条件。
func (s *DoctorService) resolveSubjectComboID(ctx context.Context, subjectID uint32) (uint32, error) {
	subject, err := s.subjectRepo.GetEntityAdmin(ctx, subjectID)
	if err != nil {
		return 0, err
	}
	if subject == nil {
		return 0, adminV1.ErrorNotFound("受试记录不存在")
	}
	act, err := s.activityRepo.GetByCodeOrNil(ctx, subject.ActivityCode)
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询活动场次失败: code=%s err=%v", subject.ActivityCode, err)
		return 0, adminV1.ErrorInternalServerError("查询活动场次失败")
	}
	// 活动未建档或未绑定组合：均视作未绑定
	if act == nil || act.TestComboID == nil {
		return 0, nil
	}
	return *act.TestComboID, nil
}

// buildSubjectTestItems 取组合明细并按测试类型过滤（typeCode 空=不过滤）。
func (s *DoctorService) buildSubjectTestItems(
	ctx context.Context, comboID uint32, typeCode string,
) (*screeningV1.GetSubjectTestItemsResponse, error) {
	// 复用 TST 组合详情装配（条目全量 + 类型名 + sort_order 排序），禁重复实现
	detail, err := s.tstComboService.Get(ctx, &hearingtestV1.GetTestComboRequest{
		QueryBy: &hearingtestV1.GetTestComboRequest_Id{Id: comboID},
	})
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询测试组合明细失败: comboId=%d err=%v", comboID, err)
		return nil, adminV1.ErrorInternalServerError("查询测试组合失败")
	}
	items, err := s.filterItemsByTypeCode(ctx, detail.GetItems(), typeCode)
	if err != nil {
		return nil, err
	}
	return &screeningV1.GetSubjectTestItemsResponse{
		ComboId:   comboID,
		ComboName: detail.GetData().GetName(),
		Items:     items,
	}, nil
}

// filterItemsByTypeCode 按测试类型编码过滤挂载条目（typeCode 空=全量返回）。
// 条目上只有 test_type_id，故先由编码解析出类型 ID 再过滤（一次查询，非逐条回查）。
func (s *DoctorService) filterItemsByTypeCode(
	ctx context.Context, items []*hearingtestV1.TestComboItemDetail, typeCode string,
) ([]*hearingtestV1.TestComboItemDetail, error) {
	if typeCode == "" {
		return items, nil
	}
	types, err := s.tstTypeRepo.GetByCodes(ctx, []string{typeCode})
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询测试类型失败: code=%s err=%v", typeCode, err)
		return nil, adminV1.ErrorInternalServerError("查询测试类型失败")
	}
	// 类型编码不存在：返回空集，前端呈现空态（不报错，配置问题不应阻断页面）
	if len(types) == 0 {
		return nil, nil
	}
	return pickItemsOfType(items, types[0].ID), nil
}

// pickItemsOfType 挑出属于指定测试类型的挂载条目（保持入参顺序）。
func pickItemsOfType(
	items []*hearingtestV1.TestComboItemDetail, typeID uint32,
) []*hearingtestV1.TestComboItemDetail {
	out := make([]*hearingtestV1.TestComboItemDetail, 0, len(items))
	for _, it := range items {
		if it.GetItem().GetTestTypeId() == typeID {
			out = append(out, it)
		}
	}
	return out
}

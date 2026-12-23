package service

import (
	"context"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
)

// updatableActivityFields 允许经 updateMask 更新的活动字段白名单（驼峰）。
// 与 repo.applyUpdateFields 的 case 完全对齐；code 创建后不可变、status 由发布/关闭专用接口变更，
// version/qr*/published*/closed*/tenantId/系统字段一律不可经编辑接口写入。
var updatableActivityFields = map[string]bool{
	"name": true, "startDate": true, "endDate": true,
	"placeName": true, "province": true, "city": true, "district": true, "address": true,
	"longitude": true, "latitude": true, "communityCode": true,
	"questionnaireId": true, "testComboId": true, "remark": true,
}

// normalizeActivityUpdateMask 归一化活动 mask 路径（蛇形→驼峰）并做白名单校验。
// code 单独提示“活动编码创建后不可修改”；白名单外字段（含 id/version/qr*/系统字段）一律拒绝。
func normalizeActivityUpdateMask(paths []string) ([]string, error) {
	// 空 mask 无法确定更新范围，直接拦截
	if len(paths) == 0 {
		return nil, adminV1.ErrorBadRequest("updateMask不能为空")
	}
	normalized := make([]string, 0, len(paths))
	for _, p := range paths {
		np := snakeToCamel(p)
		// 活动编码创建后不可变（前端不应携带，携带即拒）
		if np == "code" {
			return nil, adminV1.ErrorBadRequest("活动编码创建后不可修改")
		}
		// 白名单外字段一律拒绝（含 id/version/qr*/系统字段）
		if !updatableActivityFields[np] {
			return nil, adminV1.ErrorBadRequest("不支持更新的字段: %s", p)
		}
		normalized = append(normalized, np)
	}
	return normalized, nil
}

// validateActivityComboRequired 校验测试组合必填（Create/Update 统一约束）。
// 组合是活动核心业务内容，新建/编辑均强制必填（发布校验 validatePublish ④ 已有，前移到草稿阶段）。
// English: validate test combo is required for both create and update.
func validateActivityComboRequired(d *actV1.Activity) error {
	// nil 与 0 一并视为「未配置」（清空关联的历史数据可能落 0 而非 NULL）
	if d == nil || derefU32(d.TestComboId) == 0 {
		return adminV1.ErrorBadRequest("请关联测试组合")
	}
	return nil
}

// validateActivitySessionRange 校验场次时间区间（endDate >= startDate，允许同一天单日活动）。
// 语义对齐发布校验 validatePublish ① 的 EndDate.After||Equal 规则，前移到草稿阶段。
// English: validate session range so that endDate is not earlier than startDate.
func validateActivitySessionRange(d *actV1.Activity) error {
	// 两个时间都非空才比较（单一为空由各调用方按必填规则另行拦截）
	if d == nil || d.StartDate == nil || d.EndDate == nil {
		return nil
	}
	start, end := d.StartDate.AsTime(), d.EndDate.AsTime()
	// 结束早于开始 → 拒绝
	if end.Before(start) {
		return adminV1.ErrorBadRequest("场次结束时间不得早于开始时间")
	}
	return nil
}

// validateActivityUpdate 校验编辑请求（按 mask 部分更新，缺字段取当前详情回填后整体校验）。
// 半更新场景：mask 未含 testComboId/startDate/endDate 时，用当前详情的值作为基线，保证半更新也满足约束。
// English: validate update request by merging current detail baseline for mask-partial updates.
func (s *ActivityService) validateActivityUpdate(ctx context.Context, id uint32, data *actV1.Activity, paths []string) error {
	// 当前详情回填基线（半更新场景：请求未带字段时用当前值校验）
	baseline, err := s.activityRepo.Get(ctx, id)
	if err != nil {
		return err
	}
	comboID, start, end := baseline.GetTestComboId(), baseline.StartDate, baseline.EndDate
	// mask 命中字段以请求值为准
	for _, p := range paths {
		switch p {
		case "testComboId":
			comboID = data.GetTestComboId()
		case "startDate":
			start = data.StartDate
		case "endDate":
			end = data.EndDate
		}
	}
	// 组合必填
	if comboID == 0 {
		return adminV1.ErrorBadRequest("请关联测试组合")
	}
	// 场次时间区间（回填后整体比较）
	if start != nil && end != nil && end.AsTime().Before(start.AsTime()) {
		return adminV1.ErrorBadRequest("场次结束时间不得早于开始时间")
	}
	return nil
}

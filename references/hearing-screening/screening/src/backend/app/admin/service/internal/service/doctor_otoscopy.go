package service

import (
	"context"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

const maxOtoscopyImages = 10

// GetOtoscopyImages 获取按文件分组的耳镜图文报告，并保留兼容扁平图片列表。
func (s *DoctorService) GetOtoscopyImages(
	ctx context.Context,
	req *screeningV1.GetOtoscopyImagesRequest,
) (*screeningV1.GetOtoscopyImagesResponse, error) {
	s.log.WithContext(ctx).Infof("【医生端-耳镜图片】请求=%+v", req)
	if req == nil || req.GetSubjectId() == 0 {
		return nil, adminV1.ErrorBadRequest("subjectId 不能为空")
	}
	files, err := s.deviceFileRepo.ListBySubjectRecord(ctx, req.GetSubjectId())
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询设备文件失败: %v", err)
		return emptyOtoscopyResponse(), nil
	}
	return s.buildSubjectOtoscopyResponse(ctx, files)
}

// buildSubjectOtoscopyResponse 批量查询 Action 并装配稳定顺序的响应。
func (s *DoctorService) buildSubjectOtoscopyResponse(
	ctx context.Context,
	files []*ent.DeviceFile,
) (*screeningV1.GetOtoscopyImagesResponse, error) {
	if len(files) == 0 {
		return emptyOtoscopyResponse(), nil
	}
	actionsByFile, err := s.deviceFileRepo.ListActionsByFileIDs(ctx, deviceFileIDs(files))
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询耳镜 Action 失败: %v", err)
		return emptyOtoscopyResponse(), nil
	}
	response, issues := buildOtoscopyResponse(files, actionsByFile, maxOtoscopyImages)
	logOtoscopyParseIssues(s.log, ctx, issues)
	return response, nil
}

// deviceFileIDs 提取批量查询所需的文件 ID。
func deviceFileIDs(files []*ent.DeviceFile) []uint32 {
	ids := make([]uint32, 0, len(files))
	for _, file := range files {
		if file != nil {
			ids = append(ids, file.ID)
		}
	}
	return ids
}

// emptyOtoscopyResponse 返回稳定的空数组响应。
func emptyOtoscopyResponse() *screeningV1.GetOtoscopyImagesResponse {
	return &screeningV1.GetOtoscopyImagesResponse{
		Images:  []*screeningV1.OtoscopyImage{},
		Reports: []*screeningV1.OtoscopyReport{},
	}
}

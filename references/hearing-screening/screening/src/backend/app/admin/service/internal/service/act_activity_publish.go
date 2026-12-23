package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tx7do/go-utils/trans"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	identityV1 "go-wind-admin/api/gen/go/identity/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/qrcodegen"
)

// Publish 发布活动（PRD 接口 6；ACT-06）：5 项校验 -> 深拷贝快照 -> 二维码 -> 条件更新事务
func (s *ActivityService) Publish(ctx context.Context, req *actV1.PublishActivityRequest) (*actV1.PublishActivityResponse, error) {
	s.log.Infof("【活动管理-发布活动】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 取活动实体（须草稿态）
	a, err := s.activityRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if a.Status != "DRAFT" {
		return nil, adminV1.ErrorConflict("活动已发布")
	}
	// ① 5 项前置校验
	if err = s.validatePublish(ctx, a); err != nil {
		return nil, err
	}
	// ② 深拷贝快照（事务前构建）；未关联问卷的活动无问卷快照可建，qSnap 保持 nil 由仓储跳过写入
	var qSnap *data.SnapshotPayload
	if qid := derefU32(a.QuestionnaireID); qid != 0 {
		if qSnap, err = s.buildQuestionnaireSnapshot(ctx, qid); err != nil {
			return nil, err
		}
	}
	cSnap, err := s.buildComboSnapshot(ctx, derefU32(a.TestComboID))
	if err != nil {
		return nil, err
	}
	// ③ 生成验证码 + 二维码成品图（事务前 IO，失败补偿：GetQrCode 懒生成）
	verifyCode, err := qrcodegen.GenerateVerifyCode()
	if err != nil {
		s.log.Errorf("生成活动验证码失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("生成验证码失败")
	}
	imageUrl := s.generateAndSaveQrImage(ctx, a.ID, ptrToString(a.Code), ptrToString(a.Name), verifyCode)
	// ④ 事务：写快照 + QR 字段 + 条件更新 DRAFT->PUBLISHED（affected=0->已发布）
	if err = s.activityRepo.Publish(ctx, &data.ActivityPublishParams{
		Id: a.ID, Version: a.Version, OperatorId: operator.GetUserId(),
		QrVerifyCode: verifyCode, QrImageUrl: imageUrl,
		Questionnaire: qSnap, TestCombo: cSnap,
	}); err != nil {
		return nil, err
	}
	// 返回运营提醒（ACT-R33）
	return &actV1.PublishActivityResponse{
		Id:       a.ID,
		Reminder: "请确认现场执行医生所属门店已在协办门店列表中",
	}, nil
}

// Close 关闭活动（PRD 接口 7；ACT-10）：条件更新 status∈{PUBLISHED,IN_PROGRESS}->CLOSED
func (s *ActivityService) Close(ctx context.Context, req *actV1.CloseActivityRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-关闭活动】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 取活动拿 version
	a, err := s.activityRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if err = s.activityRepo.Close(ctx, req.GetId(), a.Version, operator.GetUserId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// GetQrCode 查看活动二维码（PRD 接口 17；仅 activity:qrcode:view）
func (s *ActivityService) GetQrCode(ctx context.Context, req *actV1.GetActivityQrCodeRequest) (*actV1.ActivityQrCode, error) {
	s.log.Infof("【活动管理-查看二维码】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	a, err := s.activityRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 草稿态无二维码
	if a.Status == "DRAFT" {
		return nil, adminV1.ErrorNotFound("活动未发布，无活动二维码")
	}
	imageUrl := ptrToString(a.QrImageURL)
	// 懒生成（发布时图片生成失败的补偿）
	if imageUrl == "" && ptrToString(a.Code) != "" {
		imageUrl = s.generateAndSaveQrImage(ctx, a.ID, ptrToString(a.Code), ptrToString(a.Name), ptrToString(a.QrVerifyCode))
	}
	return &actV1.ActivityQrCode{
		ActivityId:        trans.Ptr(a.ID),
		QrImageUrl:        trans.Ptr(imageUrl),
		VerifyCode:        a.QrVerifyCode,
		QrRefreshedAt:     timeToTimestamppb(a.QrRefreshedAt),
		QrRefreshedBy:     a.QrRefreshedBy,
		QrRefreshedByName: trans.Ptr(s.queryUserName(ctx, a.QrRefreshedBy)),
	}, nil
}

// RefreshQrCode 刷新活动验证码（PRD 接口 18；ACT-R12）：仅已发布/进行中，重生成验证码 + 重绘成品图
func (s *ActivityService) RefreshQrCode(ctx context.Context, req *actV1.RefreshActivityQrCodeRequest) (*actV1.ActivityQrCode, error) {
	s.log.Infof("【活动管理-刷新验证码】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.activityRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 仅已发布/进行中可刷新（终态返失效）
	if a.Status != "PUBLISHED" && a.Status != "IN_PROGRESS" {
		return nil, adminV1.ErrorBadRequest("活动二维码已失效")
	}
	// 生成新验证码
	newCode, err := qrcodegen.GenerateVerifyCode()
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("生成验证码失败")
	}
	// 事务内行锁覆盖验证码（旧码立即失效）
	if _, _, err = s.activityRepo.RefreshQrCode(ctx, req.GetId(), operator.GetUserId(), newCode); err != nil {
		return nil, err
	}
	// 重绘成品图（新验证码 -> 新 QR 内容）
	imageUrl := s.generateAndSaveQrImage(ctx, a.ID, ptrToString(a.Code), ptrToString(a.Name), newCode)
	return &actV1.ActivityQrCode{
		ActivityId:        trans.Ptr(a.ID),
		QrImageUrl:        trans.Ptr(imageUrl),
		VerifyCode:        trans.Ptr(newCode),
		QrRefreshedAt:     timestamppb.Now(),
		QrRefreshedBy:     trans.Ptr(operator.GetUserId()),
		QrRefreshedByName: trans.Ptr(s.queryUserName(ctx, trans.Ptr(operator.GetUserId()))),
	}, nil
}

// validatePublish 发布前置 5 项校验（ACT-R32）
func (s *ActivityService) validatePublish(ctx context.Context, a *ent.ActActivity) error {
	// ① 场次齐备
	if ptrToString(a.Name) == "" || a.StartDate == nil || a.EndDate == nil {
		return adminV1.ErrorBadRequest("请完善活动场次时间")
	}
	if !a.EndDate.After(*a.StartDate) && !a.EndDate.Equal(*a.StartDate) {
		return adminV1.ErrorBadRequest("结束日期不得早于开始日期")
	}
	// ② 地点齐备（communityCode 归属社区选填，发布不强制；契约修订 2026-07-18）
	if ptrToString(a.PlaceName) == "" || ptrToString(a.Province) == "" || ptrToString(a.City) == "" ||
		ptrToString(a.District) == "" || ptrToString(a.Address) == "" || a.Longitude == nil || a.Latitude == nil {
		return adminV1.ErrorBadRequest("请完善活动地点信息")
	}
	// ③ 问卷「选填但填了就必须有效」（活动-问卷解耦，计划 203834）：
	// 未关联问卷的活动允许发布——受试者扫码签到后直接走知情同意 → 移步检测室，不作答问卷。
	// 注意组合（④）不放松：无问卷时检测是活动的唯一业务内容，测试组合必须存在。
	// nil 与 0 一并视为「未配置」：清空关联的历史数据可能落 0 而非 NULL
	if derefU32(a.QuestionnaireID) != 0 {
		if _, err := s.questionnaireRepo.GetOne(ctx, *a.QuestionnaireID); err != nil {
			return adminV1.ErrorBadRequest("关联的问卷已被删除，请重新选择")
		}
	}
	// ④ 已关联组合且未删除
	if a.TestComboID == nil {
		return adminV1.ErrorBadRequest("请关联测试组合后再发布")
	}
	if _, err := s.tstTestComboRepo.GetOne(ctx, *a.TestComboID); err != nil {
		return adminV1.ErrorBadRequest("关联的测试组合已被删除，请重新选择")
	}
	// ⑤ 协办门店 ≥1（不校验启停）
	cnt, err := s.storeRepo.CountByActivity(ctx, a.ID)
	if err != nil {
		return err
	}
	if cnt == 0 {
		return adminV1.ErrorBadRequest("请至少添加一家协办门店后再发布")
	}
	return nil
}

// buildQuestionnaireSnapshot 深拷贝问卷快照（问卷 + items + problems，protojson，ID 原值保留，ACT-R16）
func (s *ActivityService) buildQuestionnaireSnapshot(ctx context.Context, questionnaireID uint32) (*data.SnapshotPayload, error) {
	// 问卷 proto（含 scoring_rules/struct_version）
	q, err := s.questionnaireRepo.Get(ctx, &questionnaireV1.GetQuestionnaireRequest{
		QueryBy: &questionnaireV1.GetQuestionnaireRequest_Id{Id: questionnaireID},
	})
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("读取问卷失败")
	}
	qJSON, _ := protojson.Marshal(q)
	// 挂载条目（有序）
	items, err := s.questionnaireItemRepo.ListByQuestionnaireID(ctx, questionnaireID)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("读取问卷条目失败")
	}
	itemJSONs := make([]json.RawMessage, 0, len(items))
	problemIDs := make([]uint32, 0, len(items))
	for _, it := range items {
		b, _ := protojson.Marshal(it)
		itemJSONs = append(itemJSONs, b)
		problemIDs = append(problemIDs, it.GetProblemId())
	}
	// 题目（一次 IN，禁逐条）
	problemJSONs := make([]json.RawMessage, 0)
	if len(problemIDs) > 0 {
		problems, err := s.problemRepo.GetByIDs(ctx, problemIDs)
		if err != nil {
			return nil, adminV1.ErrorInternalServerError("读取题目失败")
		}
		for _, p := range problems {
			b, _ := protojson.Marshal(p)
			problemJSONs = append(problemJSONs, b)
		}
	}
	content, _ := json.Marshal(map[string]any{
		"questionnaire": json.RawMessage(qJSON),
		"items":         itemJSONs,
		"problems":      problemJSONs,
	})
	return &data.SnapshotPayload{
		SourceID:            questionnaireID,
		SourceStructVersion: q.GetStructVersion(),
		Content:             string(content),
	}, nil
}

// buildComboSnapshot 深拷贝测试组合快照（组合 + 条目 + 测试条目，ACT-R17）
func (s *ActivityService) buildComboSnapshot(ctx context.Context, comboID uint32) (*data.SnapshotPayload, error) {
	c, err := s.tstTestComboRepo.Get(ctx, &hearingtestV1.GetTestComboRequest{
		QueryBy: &hearingtestV1.GetTestComboRequest_Id{Id: comboID},
	})
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("读取测试组合失败")
	}
	cJSON, _ := protojson.Marshal(c)
	// 组合条目（ent）
	ciRows, err := s.tstTestComboItemRepo.ListByComboID(ctx, comboID)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("读取组合条目失败")
	}
	itemIDs := make([]uint32, 0, len(ciRows))
	ciJSONs := make([]json.RawMessage, 0, len(ciRows))
	for _, ci := range ciRows {
		b, _ := json.Marshal(ci)
		ciJSONs = append(ciJSONs, b)
		if ci.TestItemID != 0 {
			itemIDs = append(itemIDs, ci.TestItemID)
		}
	}
	// 测试条目（一次 IN，GetByIDs 返回 ent 实体）
	tiJSONs := make([]json.RawMessage, 0)
	if len(itemIDs) > 0 {
		items, err := s.tstTestItemRepo.GetByIDs(ctx, itemIDs)
		if err != nil {
			return nil, adminV1.ErrorInternalServerError("读取测试条目失败")
		}
		for _, ti := range items {
			b, _ := json.Marshal(ti)
			tiJSONs = append(tiJSONs, b)
		}
	}
	content, _ := json.Marshal(map[string]any{
		"combo":     json.RawMessage(cJSON),
		"items":     ciJSONs,
		"testItems": tiJSONs,
	})
	return &data.SnapshotPayload{
		SourceID:            comboID,
		SourceStructVersion: c.GetStructVersion(),
		Content:             string(content),
	}, nil
}

// buildActivityQrContent 活动二维码内容（activityCode + verifyCode；最终形态待 Q-A5/A7 定档）
func buildActivityQrContent(activityCode, verifyCode string) string {
	return fmt.Sprintf(`{"code":"%s","vc":"%s"}`, activityCode, verifyCode)
}

// generateAndSaveQrImage 渲染活动二维码成品图并上传 MinIO、回填地址；失败仅记日志（补偿：GetQrCode 懒生成）
func (s *ActivityService) generateAndSaveQrImage(ctx context.Context, activityId uint32, activityCode, activityName, verifyCode string) string {
	pngData, err := qrcodegen.RenderQrPng(buildActivityQrContent(activityCode, verifyCode), activityName)
	if err != nil {
		s.log.Errorf("渲染活动二维码失败 activityId=%d: %s", activityId, err.Error())
		return ""
	}
	objectName := fmt.Sprintf("activity/qrcode/%d.png", activityId)
	_, _, downloadUrl, err := s.minioClient.UploadFile(ctx, oss.ContentTypeToBucketName("image/png"), objectName, "image/png", pngData)
	if err != nil {
		s.log.Errorf("上传活动二维码失败 activityId=%d: %s", activityId, err.Error())
		return ""
	}
	if err = s.activityRepo.UpdateQrImageUrl(ctx, activityId, downloadUrl); err != nil {
		return ""
	}
	return downloadUrl
}

// queryUserName 按用户 ID 查询姓名（二维码刷新人回填；非循环逐条，本接口仅一人）
func (s *ActivityService) queryUserName(ctx context.Context, userId *uint32) string {
	if userId == nil || *userId == 0 {
		return ""
	}
	user, err := s.userRepo.Get(ctx, &identityV1.GetUserRequest{
		QueryBy: &identityV1.GetUserRequest_Id{Id: *userId},
	})
	if err != nil || user == nil {
		return ""
	}
	// 优先昵称，其次用户名
	if n := user.GetNickname(); n != "" {
		return n
	}
	return user.GetUsername()
}

// derefU32 安全解引用 uint32 指针
func derefU32(p *uint32) uint32 {
	if p == nil {
		return 0
	}
	return *p
}

// timeToTimestamppb *time.Time -> *timestamppb.Timestamp（nil 安全）
func timeToTimestamppb(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

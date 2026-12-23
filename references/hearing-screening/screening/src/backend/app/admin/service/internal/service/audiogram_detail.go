package service

import (
	"context"
	"math"
	"strings"
	"time"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// audiogramCandidate 记录最新听力图裁决所需的稳定排序键。
type audiogramCandidate struct {
	value      *screeningV1.Audiogram // 结构化听力图
	measuredAt time.Time              // 有效测量时间
	hasTime    bool                   // 是否取得有效时间
	fileID     uint32                 // 文件 ID 兜底键
	actionID   uint32                 // Action ID 兜底键
}

// buildAudiogramFromAction 把纯音 Action 的 typed JSON 装配为共享 Proto。
func buildAudiogramFromAction(action *ent.DeviceFileAction) *screeningV1.Audiogram {
	if action == nil || !strings.EqualFold(action.Category, "audiogram") {
		return nil
	}
	typed, ok := parseXmlTyped(action.ParsedJSON)
	if !ok || typed == nil {
		return nil
	}
	curves := buildAudiogramCurves(typed.ToneThr)
	if len(curves) == 0 {
		return nil
	}
	return &screeningV1.Audiogram{
		DeviceFileId: optionalUint32(action.DeviceFileID),
		ActionTime:   optionalString(action.ActionTime),
		Curves:       curves,
	}
}

// buildAudiogramCurves 过滤空曲线并保持设备 XML 顺序。
func buildAudiogramCurves(raw []xmlToneThrCurve) []*screeningV1.AudiogramCurve {
	curves := make([]*screeningV1.AudiogramCurve, 0, len(raw))
	for _, item := range raw {
		// 无有效主听阈点的曲线不进入业务模型。
		if curve := buildAudiogramCurve(item); curve != nil {
			curves = append(curves, curve)
		}
	}
	return curves
}

// buildAudiogramCurve 装配单条纯音曲线。
func buildAudiogramCurve(raw xmlToneThrCurve) *screeningV1.AudiogramCurve {
	points := buildAudiogramPoints(raw.Points)
	if len(points) == 0 {
		return nil
	}
	return &screeningV1.AudiogramCurve{
		Side:              stringValue(raw.Side),
		Conduction:        stringValue(raw.Conduction),
		Output:            stringValue(raw.Output),
		Transducer:        stringValue(raw.Transducer),
		MaskingOutput:     optionalString(stringValue(raw.MaskingOutput)),
		MaskingTransducer: optionalString(stringValue(raw.MaskingTransducer)),
		Points:            points,
	}
}

// buildAudiogramPoints 过滤非法主频率/阈值并保持原始顺序。
func buildAudiogramPoints(raw []xmlToneThrPoint) []*screeningV1.AudiogramPoint {
	points := make([]*screeningV1.AudiogramPoint, 0, len(raw))
	for _, item := range raw {
		// 主频率和主阈值同时有效才构成可展示频点。
		if point := buildAudiogramPoint(item); point != nil {
			points = append(points, point)
		}
	}
	return points
}

// buildAudiogramPoint 装配单个频点并保留可选 0 dB 掩蔽。
func buildAudiogramPoint(raw xmlToneThrPoint) *screeningV1.AudiogramPoint {
	if !validFrequency(raw.FreqHz) || !validLevel(raw.ThresholdDb) {
		return nil
	}
	point := &screeningV1.AudiogramPoint{
		FreqHz:        *raw.FreqHz,
		ThresholdDbHl: *raw.ThresholdDb,
		ResponseStatus: audiogramResponseStatus(
			stringValue(raw.ResponseStatus), stringValue(raw.RawStatus),
		),
		RawStatus: optionalString(stringValue(raw.RawStatus)),
	}
	applyAudiogramMasking(point, raw)
	return point
}

// applyAudiogramMasking 仅在掩蔽强度有效时设置掩蔽字段。
func applyAudiogramMasking(point *screeningV1.AudiogramPoint, raw xmlToneThrPoint) {
	if !validLevel(raw.MaskingDb) {
		return
	}
	value := *raw.MaskingDb
	point.MaskingDbHl = &value
	// 设备未给 Freq2 时展示层按契约回退主频率。
	if validFrequency(raw.MaskingFreqHz) {
		frequency := *raw.MaskingFreqHz
		point.MaskingFreqHz = &frequency
	}
}

// audiogramResponseStatus 把历史/新格式状态归一为共享枚举。
func audiogramResponseStatus(status, rawStatus string) screeningV1.AudiogramResponseStatus {
	// 新格式 responseStatus 和历史原状态任一明确 NoResponse 即视为无应答。
	if strings.EqualFold(status, "no_response") || strings.EqualFold(rawStatus, "NoResponse") {
		return screeningV1.AudiogramResponseStatus_AUDIOGRAM_RESPONSE_STATUS_NO_RESPONSE
	}
	return screeningV1.AudiogramResponseStatus_AUDIOGRAM_RESPONSE_STATUS_NORMAL
}

// validFrequency 校验听力图频率有限且位于设备合理范围。
func validFrequency(value *float64) bool {
	return value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0) && *value > 0 && *value <= 100000
}

// validLevel 校验听力级有限且位于宽松设备合理范围。
func validLevel(value *float64) bool {
	return value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0) && *value >= -200 && *value <= 300
}

// stringValue 读取可选字符串并去除首尾空白。
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// optionalUint32 把正整数转换为可选字段。
func optionalUint32(value uint32) *uint32 {
	if value == 0 {
		return nil
	}
	return &value
}

// selectLatestAudiogram 从已批量查询的文件和 Action 中稳定选择最近有效听力图。
func selectLatestAudiogram(
	files []*ent.DeviceFile,
	actionsByFile map[uint32][]*ent.DeviceFileAction,
) *screeningV1.Audiogram {
	latest := selectLatestAudiogramCandidate(files, actionsByFile)
	if latest == nil {
		return nil
	}
	return latest.value
}

// selectLatestAudiogramCandidate 遍历批量结果并返回最近候选。
func selectLatestAudiogramCandidate(
	files []*ent.DeviceFile,
	actionsByFile map[uint32][]*ent.DeviceFileAction,
) *audiogramCandidate {
	var latest *audiogramCandidate
	for _, file := range files {
		// 空文件实体不参与候选。
		if file == nil {
			continue
		}
		for _, action := range actionsByFile[file.ID] {
			candidate := newAudiogramCandidate(file, action)
			if candidate != nil && candidate.after(latest) {
				latest = candidate
			}
		}
	}
	return latest
}

// newAudiogramCandidate 为有效纯音 Action 建立排序候选。
func newAudiogramCandidate(file *ent.DeviceFile, action *ent.DeviceFileAction) *audiogramCandidate {
	value := buildAudiogramFromAction(action)
	if value == nil {
		return nil
	}
	measuredAt, hasTime := audiogramMeasuredAt(file, action)
	return &audiogramCandidate{
		value: value, measuredAt: measuredAt, hasTime: hasTime,
		fileID: file.ID, actionID: action.ID,
	}
}

// audiogramMeasuredAt 解析 Action 时间，失败时回退文件修改时间。
func audiogramMeasuredAt(file *ent.DeviceFile, action *ent.DeviceFileAction) (time.Time, bool) {
	if action != nil {
		// OTOsuite ActionTime 是带高精度小数的 RFC3339。
		if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(action.ActionTime)); err == nil {
			return parsed, true
		}
	}
	if file != nil && !file.FileModifiedAt.IsZero() {
		return file.FileModifiedAt, true
	}
	return time.Time{}, false
}

// after 判断当前候选是否晚于已有候选。
func (candidate *audiogramCandidate) after(current *audiogramCandidate) bool {
	if current == nil || candidate.hasTime != current.hasTime {
		return current == nil || candidate.hasTime
	}
	if candidate.hasTime && !candidate.measuredAt.Equal(current.measuredAt) {
		return candidate.measuredAt.After(current.measuredAt)
	}
	if candidate.fileID != current.fileID {
		return candidate.fileID > current.fileID
	}
	return candidate.actionID > current.actionID
}

// loadLatestAudiogram 用两次批量查询加载受试者最近有效纯音听力图。
func (s *DoctorService) loadLatestAudiogram(
	ctx context.Context,
	subjectID uint32,
) (*screeningV1.Audiogram, error) {
	files, err := s.deviceFileRepo.ListBySubjectRecord(ctx, subjectID)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	actions, err := s.deviceFileRepo.ListActionsByFileIDs(ctx, deviceFileIDs(files))
	if err != nil {
		return nil, err
	}
	return selectLatestAudiogram(files, actions), nil
}

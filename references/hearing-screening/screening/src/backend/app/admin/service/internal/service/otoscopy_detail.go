package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/go-kratos/kratos/v2/log"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/otoxml"
)

// OtoscopyParseIssue 描述单个坏 Action 或坏图片的降级信息。
type OtoscopyParseIssue struct {
	FileID     uint32 // FileID 是来源设备文件 ID。
	ActionID   uint32 // ActionID 是来源解析 Action ID。
	ImageIndex int    // ImageIndex 是从 1 开始的图片索引；0 表示 Action 级错误。
	Reason     string // Reason 是跳过原因。
}

// otoscopyActionPayload 是 parsed_json 的双层兼容结构。
type otoscopyActionPayload struct {
	Generic json.RawMessage `json:"generic"` // Generic 是历史无损 XML 结构。
	Typed   json.RawMessage `json:"typed"`   // Typed 是新强类型结构。
}

// otoscopyImageValue 是装配前的中间图片值。
type otoscopyImageValue struct {
	Image      string `json:"image"`      // Image 是 Base64 图片原文。
	Comment    string `json:"comment"`    // Comment 是单图可选注释。
	CapturedAt string `json:"capturedAt"` // CapturedAt 是图片拍摄时间。
}

// genericOtoscopyImage 是历史 generic 结构中的图片值。
type genericOtoscopyImage struct {
	Image   string `json:"Image"`   // Image 是 Base64 图片原文。
	Comment string `json:"Comment"` // Comment 是单图可选注释。
	Date    string `json:"Date"`    // Date 是图片拍摄时间。
}

// otoscopyReportBuilder 按 Action 原序构建单文件报告。
type otoscopyReportBuilder struct {
	file        *ent.DeviceFile             // file 是当前来源文件。
	report      *screeningV1.OtoscopyReport // report 是正在构建的输出。
	comments    []string                    // comments 保存去重后的报告评语。
	commentSet  map[string]struct{}         // commentSet 用于稳定去重。
	issues      []OtoscopyParseIssue        // issues 保存可降级错误。
	imageLimit  int                         // imageLimit 是当前文件最多可追加图片数。
	hasOtoscopy bool                        // hasOtoscopy 标记文件包含耳镜 Action。
}

// logOtoscopyParseIssues 统一记录耳镜降级诊断，不输出 Base64 内容。
func logOtoscopyParseIssues(
	logger *log.Helper,
	ctx context.Context,
	issues []OtoscopyParseIssue,
) {
	for _, issue := range issues {
		logger.WithContext(ctx).Warnf(
			"耳镜图像跳过: fileId=%d actionId=%d imageIndex=%d reason=%s",
			issue.FileID, issue.ActionID, issue.ImageIndex, issue.Reason,
		)
	}
}

// buildOtoscopyResponse 按 files 顺序生成文件报告和兼容扁平图片。
func buildOtoscopyResponse(
	files []*ent.DeviceFile,
	actionsByFile map[uint32][]*ent.DeviceFileAction,
	limit int,
) (*screeningV1.GetOtoscopyImagesResponse, []OtoscopyParseIssue) {
	response := emptyOtoscopyResponse()
	issues := make([]OtoscopyParseIssue, 0)
	for _, file := range files {
		// 达到全局上限后不再开始新的报告组。
		if file == nil || len(response.Images) >= limit {
			break
		}
		report, current := assembleOtoscopyReport(file, actionsByFile[file.ID], limit-len(response.Images))
		issues = append(issues, current...)
		appendOtoscopyReport(response, report)
	}
	return response, issues
}

// appendOtoscopyReport 追加非空文件报告并稳定拍平图片。
func appendOtoscopyReport(response *screeningV1.GetOtoscopyImagesResponse, report *screeningV1.OtoscopyReport) {
	if report == nil {
		return
	}
	response.Reports = append(response.Reports, report)
	response.Images = append(response.Images, report.Images...)
}

// assembleOtoscopyReport 将单文件有序 Action 装配成耳镜图文报告。
func assembleOtoscopyReport(
	file *ent.DeviceFile,
	actions []*ent.DeviceFileAction,
	limit int,
) (*screeningV1.OtoscopyReport, []OtoscopyParseIssue) {
	builder := newOtoscopyReportBuilder(file, limit)
	for _, action := range actions {
		if action != nil {
			builder.consumeAction(action)
		}
	}
	return builder.finish()
}

// newOtoscopyReportBuilder 创建单文件报告构建器。
func newOtoscopyReportBuilder(file *ent.DeviceFile, limit int) *otoscopyReportBuilder {
	return &otoscopyReportBuilder{
		file:       file,
		imageLimit: limit,
		commentSet: make(map[string]struct{}),
		report: &screeningV1.OtoscopyReport{
			DeviceFileId: file.ID,
			FileName:     optionalString(file.FileName),
			Images:       []*screeningV1.OtoscopyImage{},
		},
	}
}

// consumeAction 按类型消费报告评语或耳镜图片。
func (b *otoscopyReportBuilder) consumeAction(action *ent.DeviceFileAction) {
	switch {
	case isJournalEntryAction(action):
		b.consumeReportComment(action)
	case isVideoOtoscopyAction(action):
		b.hasOtoscopy = true
		b.consumeImages(action)
	}
}

// consumeReportComment 读取 typed 或 generic 报告评语。
func (b *otoscopyReportBuilder) consumeReportComment(action *ent.DeviceFileAction) {
	comment, err := extractReportComment(action.ParsedJSON)
	if err != nil {
		b.addIssue(action.ID, 0, err)
		return
	}
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return
	}
	if _, exists := b.commentSet[comment]; !exists {
		b.commentSet[comment] = struct{}{}
		b.comments = append(b.comments, comment)
	}
}

// consumeImages 读取一条耳镜 Action 中保持绑定的图片、注释与日期。
func (b *otoscopyReportBuilder) consumeImages(action *ent.DeviceFileAction) {
	values, err := extractOtoscopyImageValues(action.ParsedJSON)
	if err != nil {
		b.addIssue(action.ID, 0, err)
		return
	}
	for index, value := range values {
		// 文件剩余额度耗尽后停止追加本 Action 的后续图片。
		if len(b.report.Images) >= b.imageLimit {
			break
		}
		b.appendImage(action, index, value)
	}
}

// appendImage 校验图片 MIME 后追加业务模型。
func (b *otoscopyReportBuilder) appendImage(
	action *ent.DeviceFileAction,
	index int,
	value otoscopyImageValue,
) {
	dataURI, err := normalizeImageDataURI(value.Image)
	if err != nil {
		b.addIssue(action.ID, index+1, err)
		return
	}
	b.report.Images = append(b.report.Images, &screeningV1.OtoscopyImage{
		DeviceFileId: b.file.ID,
		Side:         otoxml.VideoOtoscopySide(action.DataType),
		DataUri:      dataURI,
		ActionTime:   action.ActionTime,
		Comment:      optionalString(value.Comment),
		CapturedAt:   optionalString(value.CapturedAt),
	})
}

// addIssue 记录当前文件的可降级解析错误。
func (b *otoscopyReportBuilder) addIssue(actionID uint32, imageIndex int, err error) {
	b.issues = append(b.issues, OtoscopyParseIssue{
		FileID: b.file.ID, ActionID: actionID, ImageIndex: imageIndex, Reason: err.Error(),
	})
}

// finish 输出报告；没有耳镜 Action 的文件不生成耳镜分组。
func (b *otoscopyReportBuilder) finish() (*screeningV1.OtoscopyReport, []OtoscopyParseIssue) {
	if !b.hasOtoscopy {
		return nil, b.issues
	}
	b.report.ReportComment = optionalString(strings.Join(b.comments, "\n"))
	return b.report, b.issues
}

// isJournalEntryAction 兼容新分类和历史 unknown 分类。
func isJournalEntryAction(action *ent.DeviceFileAction) bool {
	return action.Category == "journal_entry" || strings.EqualFold(action.DataType, "JournalEntry")
}

// isVideoOtoscopyAction 判断耳镜 Action。
func isVideoOtoscopyAction(action *ent.DeviceFileAction) bool {
	return action.Category == "video_otoscopy" ||
		strings.HasPrefix(strings.ToUpper(action.DataType), "VIDEOOTOSCOPY_")
}

// extractReportComment 按 typed 优先、generic 兜底读取报告评语。
func extractReportComment(parsedJSON string) (string, error) {
	payload, err := decodeOtoscopyActionPayload(parsedJSON)
	if err != nil {
		return "", err
	}
	var typed struct {
		ReportComment string `json:"reportComment"` // ReportComment 是强类型评语。
	}
	if decodeTyped(payload.Typed, &typed) {
		return typed.ReportComment, nil
	}
	return extractGenericReportComment(payload.Generic)
}

// extractGenericReportComment 从历史 generic Text 节点解码 RTF。
func extractGenericReportComment(raw json.RawMessage) (string, error) {
	var generic struct {
		Text json.RawMessage `json:"Text"` // Text 是纯字符串或带 #text 的节点。
	}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return "", fmt.Errorf("generic JournalEntry 解析失败: %w", err)
	}
	text, err := decodeGenericText(generic.Text)
	if err != nil {
		return "", err
	}
	return otoxml.ExtractRTFText(text), nil
}

// decodeGenericText 兼容纯字符串和包含 #text 的 generic 节点。
func decodeGenericText(raw json.RawMessage) (string, error) {
	var plain string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return plain, nil
	}
	var node map[string]any
	if err := json.Unmarshal(raw, &node); err != nil {
		return "", fmt.Errorf("JournalEntry Text 解析失败: %w", err)
	}
	text, _ := node["#text"].(string)
	return text, nil
}

// extractOtoscopyImageValues 按 typed 优先、generic 兜底读取图文组。
func extractOtoscopyImageValues(parsedJSON string) ([]otoscopyImageValue, error) {
	payload, err := decodeOtoscopyActionPayload(parsedJSON)
	if err != nil {
		return nil, err
	}
	var typed struct {
		Images []otoscopyImageValue `json:"images"` // Images 是强类型图文组。
	}
	if decodeTyped(payload.Typed, &typed) {
		return typed.Images, nil
	}
	return extractGenericOtoscopyImages(payload.Generic)
}

// extractGenericOtoscopyImages 读取历史 generic 单对象或数组。
func extractGenericOtoscopyImages(raw json.RawMessage) ([]otoscopyImageValue, error) {
	var generic struct {
		Images struct {
			Items json.RawMessage `json:"VideoOtoscopyImage"` // Items 是单图或数组。
		} `json:"Images"`
	}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("generic 耳镜解析失败: %w", err)
	}
	items, err := decodeGenericOtoscopyItems(generic.Images.Items)
	if err != nil {
		return nil, err
	}
	return convertGenericOtoscopyItems(items), nil
}

// decodeGenericOtoscopyItems 兼容单对象和数组两种 XML 映射形态。
func decodeGenericOtoscopyItems(raw json.RawMessage) ([]genericOtoscopyImage, error) {
	var items []genericOtoscopyImage
	if err := json.Unmarshal(raw, &items); err == nil {
		return items, nil
	}
	var item genericOtoscopyImage
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, fmt.Errorf("generic 耳镜图片解析失败: %w", err)
	}
	return []genericOtoscopyImage{item}, nil
}

// convertGenericOtoscopyItems 将历史字段名归一到共享中间模型。
func convertGenericOtoscopyItems(items []genericOtoscopyImage) []otoscopyImageValue {
	values := make([]otoscopyImageValue, 0, len(items))
	for _, item := range items {
		values = append(values, otoscopyImageValue{
			Image: item.Image, Comment: item.Comment, CapturedAt: item.Date,
		})
	}
	return values
}

// decodeOtoscopyActionPayload 解析 parsed_json 外层。
func decodeOtoscopyActionPayload(parsedJSON string) (otoscopyActionPayload, error) {
	var payload otoscopyActionPayload
	if strings.TrimSpace(parsedJSON) == "" {
		return payload, fmt.Errorf("parsed_json 为空")
	}
	if err := json.Unmarshal([]byte(parsedJSON), &payload); err != nil {
		return payload, fmt.Errorf("parsed_json 解析失败: %w", err)
	}
	return payload, nil
}

// decodeTyped 尝试读取存在且有效的 typed 结构。
func decodeTyped(raw json.RawMessage, target any) bool {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false
	}
	return json.Unmarshal(raw, target) == nil
}

// normalizeImageDataURI 解码 Base64、嗅探 MIME 并输出规范 data URI。
func normalizeImageDataURI(source string) (string, error) {
	base64Text, err := stripImageDataURIPrefix(source)
	if err != nil {
		return "", err
	}
	decoded, err := decodeImageBase64(base64Text)
	if err != nil {
		return "", err
	}
	mimeType := http.DetectContentType(decoded)
	if mimeType != "image/jpeg" && mimeType != "image/png" {
		return "", fmt.Errorf("不支持的图片格式 %s", mimeType)
	}
	return fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(decoded)), nil
}

// stripImageDataURIPrefix 提取已有 data URI 中的 Base64 部分。
func stripImageDataURIPrefix(source string) (string, error) {
	trimmed := strings.TrimSpace(source)
	if !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return trimmed, nil
	}
	header, payload, found := strings.Cut(trimmed, ",")
	if !found || !strings.Contains(strings.ToLower(header), ";base64") {
		return "", fmt.Errorf("图片 data URI 非 Base64")
	}
	return payload, nil
}

// decodeImageBase64 兼容标准/无填充 Base64 并忽略 XML 空白。
func decodeImageBase64(source string) ([]byte, error) {
	cleaned := strings.Map(func(value rune) rune {
		if unicode.IsSpace(value) {
			return -1
		}
		return value
	}, source)
	if decoded, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
		return decoded, nil
	}
	decoded, err := base64.RawStdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, fmt.Errorf("图片 Base64 无效: %w", err)
	}
	return decoded, nil
}

// optionalString 将空白字符串归一为空字段。
func optionalString(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

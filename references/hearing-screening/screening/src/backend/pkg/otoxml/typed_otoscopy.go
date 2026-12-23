package otoxml

import (
	"encoding/xml"
	"strings"
)

func init() {
	extractors = append(extractors, &videoOtoscopyExtractor{}, &journalEntryExtractor{})
}

// videoOtoscopyExtractor 抽取视频耳镜图片、注释与拍摄时间。
type videoOtoscopyExtractor struct{}

// Match 判断当前 Action 是否为视频耳镜格式。
func (e *videoOtoscopyExtractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "videootoscopy")
}

// xmlVideoOtoscopy 按 local-name 映射视频耳镜图像集合。
type xmlVideoOtoscopy struct {
	Images []xmlVideoOtoscopyImage `xml:"Images>VideoOtoscopyImage"`
}

// xmlVideoOtoscopyImage 表示单张耳镜图片的 XML 字段。
type xmlVideoOtoscopyImage struct {
	Image   string `xml:"Image"`   // Image 是 JPEG/PNG 的 Base64 原文。
	Comment string `xml:"Comment"` // Comment 是可选的单图注释。
	Date    string `xml:"Date"`    // Date 是设备记录的拍摄时间。
}

// Extract 抽取视频耳镜图片，侧别只取自 Action.DataType。
func (e *videoOtoscopyExtractor) Extract(a Action) (map[string]any, error) {
	var raw xmlVideoOtoscopy
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	return map[string]any{
		"side":   VideoOtoscopySide(a.DataType),
		"images": extractVideoOtoscopyImages(raw.Images),
	}, nil
}

// extractVideoOtoscopyImages 按 XML 文档顺序输出非空图片。
func extractVideoOtoscopyImages(raw []xmlVideoOtoscopyImage) []map[string]any {
	images := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		// 空图片节点不进入业务结果，其他图片继续解析。
		if strings.TrimSpace(item.Image) == "" {
			continue
		}
		images = append(images, map[string]any{
			"image":      strings.TrimSpace(item.Image),
			"comment":    strings.TrimSpace(item.Comment),
			"capturedAt": strings.TrimSpace(item.Date),
		})
	}
	return images
}

// VideoOtoscopySide 将 Action.DataType 映射为稳定侧别。
func VideoOtoscopySide(dataType string) string {
	switch strings.ToUpper(strings.TrimSpace(dataType)) {
	case "VIDEOOTOSCOPY_R":
		return "right"
	case "VIDEOOTOSCOPY_L":
		return "left"
	default:
		return "unknown"
	}
}

// journalEntryExtractor 抽取耳镜报告级评语。
type journalEntryExtractor struct{}

// Match 判断当前 Action 是否为 JournalEntry 格式。
func (e *journalEntryExtractor) Match(namespace, rootName string) bool {
	return strings.Contains(strings.ToLower(namespace), "journalentry")
}

// xmlJournalEntry 按 local-name 映射 JournalEntry 文本。
type xmlJournalEntry struct {
	Text string `xml:"Text"` // Text 可能是纯文本或 RTF。
}

// Extract 解码 JournalEntry，并输出独立的报告级评语字段。
func (e *journalEntryExtractor) Extract(a Action) (map[string]any, error) {
	var raw xmlJournalEntry
	if err := xml.Unmarshal(normalizeEncoding(a.PublicXML), &raw); err != nil {
		return nil, err
	}
	return map[string]any{"reportComment": ExtractRTFText(raw.Text)}, nil
}

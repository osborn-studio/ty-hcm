// 受控业务请求的身份及字段用途遵守与角色上限一致的词汇。
package accesscase

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

var (
	caseID   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)                        // 案例及受控对象标识
	filename = regexp.MustCompile(`^[A-Za-z0-9_-]{1,124}\.txt$`)                    // 单个纯文本文件名
	device   = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])\.txt$`) // 保留设备名
)

// valid 文件加载和业务办理都拒绝不完整的案例。
func (c Case) valid() bool {
	if c.TenantID == 0 || c.BookID <= 0 || !caseID.MatchString(c.ID) || !caseID.MatchString(c.ItemID) || !caseID.MatchString(c.ObjectID) {
		return false
	}
	if !clean(c.Title, 120) || !day(c.Day) || strings.ContainsRune(c.Text, 0) {
		return false
	}
	if c.Maker != "" && !clean(c.Maker, 64) || c.Subject != "" && !clean(c.Subject, 64) {
		return false
	}
	// 案例指定实际所需的用途，审批节点和流程须同时出现。
	p := scopecatalog.Profile{Fields: c.Fields, States: []string{c.state()}, Flow: c.Flow, Node: c.Node}
	if _, err := scopecatalog.NormalizeProfile(&p); err != nil {
		return false
	}
	return c.fileAllowed()
}

// clean 列表摘要和身份键不能包含不可见控制字符或首尾空白。
func clean(value string, limit int) bool {
	return value != "" && value == strings.TrimSpace(value) && utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, unicode.IsControl) < 0
}

// day 业务日使用完整的公历日期，不按请求时区推定。
func day(text string) bool {
	v, err := time.Parse(time.DateOnly, text)
	return err == nil && v.Year() > 0
}

// fileAllowed 明确下载事项、文件名和所有导出字段用途必须同时成立。
func (c Case) fileAllowed() bool {
	if c.Filename == "" {
		return c.ItemID != "export.download"
	}
	if c.ItemID != "export.download" || !filename.MatchString(c.Filename) || device.MatchString(c.Filename) {
		return false
	}
	for _, uses := range c.Fields {
		if !slices.Contains(uses, "export") {
			return false
		}
	}
	return len(c.Fields) > 0
}

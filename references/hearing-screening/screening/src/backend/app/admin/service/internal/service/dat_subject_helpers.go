package service

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
)

// activityCodePattern 场次编码格式(survey.yaml 约定 ^ACT-\d{8}-\d{2,3}$,日期段承载 D-8 口径)。
var activityCodePattern = regexp.MustCompile(`^ACT-(\d{8})-\d{2,3}$`)

// datPhonePattern 大陆手机号(模块 PRD §6)。
var datPhonePattern = regexp.MustCompile(`^1\d{10}$`)

// maskName 姓名脱敏:保留姓氏(首字符)+固定两星(不泄露长度;空串原样=待补录)。
func maskName(name string) string {
	// 空=待补录,不脱敏
	if name == "" {
		return ""
	}
	runes := []rune(name)
	return string(runes[0]) + "**"
}

// maskPhone 手机号脱敏:掩中间四位;非 11 位异形值整体掩(防脏数据泄露)。
func maskPhone(phone string) string {
	// 空直接返回
	if phone == "" {
		return ""
	}
	// 标准 11 位:1xx****xxxx
	if len(phone) == 11 {
		return phone[:3] + "****" + phone[7:]
	}
	return "***"
}

// maskSubjectRecord 对 DTO 就地脱敏(List/Get 默认路径;Plain 路由不经过本函数)。
func maskSubjectRecord(dto *screeningV1.SubjectRecord) {
	// nil 保护
	if dto == nil {
		return
	}
	// 姓名留姓氏
	if dto.Name != nil {
		masked := maskName(dto.GetName())
		dto.Name = &masked
	}
	// 手机号掩中间四位
	if dto.Phone != nil {
		masked := maskPhone(dto.GetPhone())
		dto.Phone = &masked
	}
}

// parseActivityStartDate 从场次编码日期段解析开始日期(D-8 主口径;失败 ok=false 走签到时间兜底)。
func parseActivityStartDate(activityCode string) (time.Time, bool) {
	m := activityCodePattern.FindStringSubmatch(activityCode)
	// 格式不符(历史脏数据)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("20060102", m[1], time.Local)
	// 非法日期(如 20261399)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// sixMonthsFloor 六个月窗口下界(BR-07:自 today 向前推 6 自然月,含当日→ start>=floor 即在窗内)。
func sixMonthsFloor(today time.Time) time.Time {
	// 按自然月回推,归一到当日零点
	d := today.AddDate(0, -6, 0)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, d.Location())
}

// withinSixMonths 判定场次开始日期是否在窗内(含边界日)。
func withinSixMonths(start, today time.Time) bool {
	return !start.Before(sixMonthsFloor(today))
}

// extractAndStripKeyword 从 query JSON 提取并剥离 keyword 键(DAT-01 关键字 OR 前缀检索;
// go-crud DSL 无 OR 语义,keyword 由服务端转三字段前缀 OR,剥离防未知键破坏 DSL 解析)。
func extractAndStripKeyword(queryJSON string) (keyword, cleaned string) {
	if strings.TrimSpace(queryJSON) == "" {
		return "", queryJSON
	}
	var m map[string]any
	// 非法 JSON 原样透传(由 DSL 层报错)
	if err := json.Unmarshal([]byte(queryJSON), &m); err != nil {
		return "", queryJSON
	}
	if v, ok := m["keyword"]; ok {
		if s, ok2 := v.(string); ok2 {
			keyword = strings.TrimSpace(s)
		}
		delete(m, "keyword")
		if out, err := json.Marshal(m); err == nil {
			return keyword, string(out)
		}
	}
	return keyword, queryJSON
}

// extractSubjectFilters 统一剥离服务端过滤键(keyword 前缀 OR + has_device_file EXISTS + accept_follow_up 等值),
// 列表/导出计数/导出取行三处同源调用,返回过滤参数与净化后 query(计划 555193 任务 0001)。
func extractSubjectFilters(queryJSON string) (data.SubjectListFilter, string) {
	keyword, cleaned := extractAndStripKeyword(queryJSON)
	hasDevice, cleaned2 := extractAndStripHasDeviceFile(cleaned)
	acceptFollowUp, cleaned3 := extractAndStripAcceptFollowUp(cleaned2)
	return data.SubjectListFilter{Keyword: keyword, HasDeviceFile: hasDevice, AcceptFollowUp: acceptFollowUp}, cleaned3
}

// extractAndStripHasDeviceFile 从 query JSON 提取并剥离 has_device_file 键
// (DSL 无跨表语义,由仓储转 EXISTS 子查询;剥离防未知键破坏 DSL 解析)。
func extractAndStripHasDeviceFile(queryJSON string) (*bool, string) {
	if strings.TrimSpace(queryJSON) == "" {
		return nil, queryJSON
	}
	var m map[string]any
	// 非法 JSON 原样透传(由 DSL 层报错)
	if err := json.Unmarshal([]byte(queryJSON), &m); err != nil {
		return nil, queryJSON
	}
	v, ok := m["has_device_file"]
	if !ok {
		return nil, queryJSON
	}
	delete(m, "has_device_file")
	out, err := json.Marshal(m)
	if err != nil {
		return nil, queryJSON
	}
	return parseTriBool(v), string(out)
}

// extractAndStripAcceptFollowUp 从 query JSON 提取并剥离 accept_follow_up 键
// (bool 字段经 DSL 字符串值解析失效,由服务端宽松解析 "true"/"false";兼容驼峰 acceptFollowUp 键)。
func extractAndStripAcceptFollowUp(queryJSON string) (*bool, string) {
	if strings.TrimSpace(queryJSON) == "" {
		return nil, queryJSON
	}
	var m map[string]any
	// 非法 JSON 原样透传(由 DSL 层报错)
	if err := json.Unmarshal([]byte(queryJSON), &m); err != nil {
		return nil, queryJSON
	}
	// 兼容蛇形 accept_follow_up 与驼峰 acceptFollowUp
	v, ok := m["accept_follow_up"]
	if !ok {
		v, ok = m["acceptFollowUp"]
	}
	if !ok {
		return nil, queryJSON
	}
	delete(m, "accept_follow_up")
	delete(m, "acceptFollowUp")
	out, err := json.Marshal(m)
	if err != nil {
		return nil, queryJSON
	}
	return parseTriBool(v), string(out)
}

// parseTriBool 宽松解析布尔(bool 或 "true"/"false" 字符串;其余视为未指定)。
func parseTriBool(v any) *bool {
	switch t := v.(type) {
	case bool:
		return &t
	case string:
		if t == "true" || t == "false" {
			b := t == "true"
			return &b
		}
	}
	return nil
}

// extractActivityCode 从 PagingRequest 的 query JSON 提取场次参数(DAT-01/02 服务端二次校验入口)。
// 支持键:activity_code / activity_code__eq(go-crud 双下划线 DSL)。
func extractActivityCode(queryJSON string) (string, bool) {
	// 空 query 无场次参数
	if queryJSON == "" {
		return "", false
	}
	var m map[string]any
	// 非法 JSON 视为无参数(由后续必填校验拦截)
	if err := json.Unmarshal([]byte(queryJSON), &m); err != nil {
		return "", false
	}
	// 两种键形态取值
	for _, key := range []string{"activity_code", "activity_code__eq"} {
		if v, ok := m[key]; ok {
			if s, ok2 := v.(string); ok2 && s != "" {
				return s, true
			}
		}
	}
	return "", false
}

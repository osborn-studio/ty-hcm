package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// exportGroup 导出列分组(两级表头第一行)。
type exportGroup struct {
	Name    string   // 分组名(九分组)
	Headers []string // 字段行(两级表头第二行)
}

// exportColumns 导出列结构:固定组 + 动态组(问卷/检测按场次绑定生成)。
type exportColumns struct {
	Groups     []exportGroup      // 顺序即列顺序
	QueItems   []queColumn        // 问卷动态列(与 Groups 内问卷组字段对齐)
	TestItems  []*ent.TstTestItem // 检测动态列(与检测三组字段顺序对齐,含耳科归问卷组)
	TestGroups []string           // 检测动态列归属分组名(与 TestItems 平行,ListColumns 契约用)
}

// queColumn 问卷动态列(挂载条目 ID ↔ 题干)。
type queColumn struct {
	ItemID uint32 // 挂载条目 ID(答卷 payload 的 itemId 锚点)
	Title  string // 题干(override 优先)
}

// presetTypeGroupName 预置测试类型 → 附录九分组名(未知类型归"其他检测")。
var presetTypeGroupName = map[string]string{
	"EAR_EXAM":      "问卷",
	"PURE_TONE":     "听阈",
	"SPEECH":        "言语",
	"OAE_IMPEDANCE": "OAE+阻抗",
}

// baseInfoHeaders 基础信息组字段(附录 5.1 基线)。
var baseInfoHeaders = []string{"受试者编号", "姓名", "年龄", "性别", "联系方式", "是否接受回访", "筛查时间"}

// placeholderGroups 未建模块占位组(附录 5.7,数据恒"—")。
var placeholderGroups = []exportGroup{
	{Name: "报告", Headers: []string{"查看报告"}},
	{Name: "回访", Headers: []string{"回访人员ID", "回访时间", "是否需要来门店", "预约门店", "门店预约时间"}},
	{Name: "核销", Headers: []string{"是否到过门店", "核销门店", "核销时间", "核销店员ID"}},
	{Name: "购机", Headers: []string{"是否购买产品", "产品型号", "购买金额", "查看发票"}},
}

// buildExportColumns 组装九分组列结构:
// 基础信息(固定) / 问卷(问卷题目+耳科条目) / 听阈 / 言语 / OAE+阻抗(组合条目按预置类型归组) / 四占位组。
func buildExportColumns(queCols []queColumn, testItems []*ent.TstTestItem, typeCodeByID map[uint32]string) *exportColumns {
	cols := &exportColumns{QueItems: queCols}
	// 检测条目按归组分桶(保持组合序)
	buckets := map[string][]*ent.TstTestItem{}
	for _, it := range testItems {
		group := presetTypeGroupName[typeCodeByID[it.TestTypeID]]
		if group == "" {
			group = "其他检测"
		}
		buckets[group] = append(buckets[group], it)
	}
	// 问卷组字段 = 问卷题目 + 耳科条目(附录 5.3 归问卷组)
	queHeaders := make([]string, 0, len(queCols)+len(buckets["问卷"]))
	for _, qc := range queCols {
		queHeaders = append(queHeaders, qc.Title)
	}
	for _, it := range buckets["问卷"] {
		queHeaders = append(queHeaders, it.Name)
	}
	// 检测组字段展开(条目名即列头)
	headersOf := func(items []*ent.TstTestItem) []string {
		hs := make([]string, 0, len(items))
		for _, it := range items {
			hs = append(hs, it.Name)
		}
		return hs
	}
	cols.Groups = append(cols.Groups, exportGroup{Name: "基础信息", Headers: baseInfoHeaders})
	cols.Groups = append(cols.Groups, exportGroup{Name: "问卷", Headers: queHeaders})
	cols.Groups = append(cols.Groups, exportGroup{Name: "听阈", Headers: headersOf(buckets["听阈"])})
	cols.Groups = append(cols.Groups, exportGroup{Name: "言语", Headers: headersOf(buckets["言语"])})
	cols.Groups = append(cols.Groups, exportGroup{Name: "OAE+阻抗", Headers: headersOf(buckets["OAE+阻抗"])})
	if extra := buckets["其他检测"]; len(extra) > 0 {
		cols.Groups = append(cols.Groups, exportGroup{Name: "其他检测", Headers: headersOf(extra)})
	}
	cols.Groups = append(cols.Groups, placeholderGroups...)
	// 检测列展开序与 Groups 一致(行组装按此序取值;平行记录归组名供列结构契约)
	for _, group := range []string{"问卷", "听阈", "言语", "OAE+阻抗", "其他检测"} {
		for _, it := range buckets[group] {
			cols.TestItems = append(cols.TestItems, it)
			cols.TestGroups = append(cols.TestGroups, group)
		}
	}
	return cols
}

// totalColumns 总列数(表头/行宽一致性)。
func (c *exportColumns) totalColumns() int {
	n := 0
	for _, g := range c.Groups {
		n += len(g.Headers)
	}
	return n
}

// answerPayloadRow 答卷 payload 单行解析结果(itemId 锚点 + problemId 题干兜底 + 题型 + 展示值/原始值)。
type answerPayloadRow struct {
	ItemID       uint32          // 挂载条目 ID(列对位锚点)
	ProblemID    uint32          // 问题库 ID(条目已删时题干兜底)
	QuestionType string          // 题型(C 端落库携带;空则由 label 解析兜底取 Problem.question_type)
	Value        string          // 展示值(数组逗号连接;export/报告旧路径用,语义不变)
	RawValue     json.RawMessage // 原始 value(JSON 结构;供 label 解析按题型展开)
}

// parseAnswerRows 解析答卷 payload 为有序行。
// payload 形态:[{itemId,problemId,questionType,value}](C 端快照约定);非法容错为空(历史数据防御)。
func parseAnswerRows(payload *string) []answerPayloadRow {
	if payload == nil || strings.TrimSpace(*payload) == "" {
		return nil
	}
	var rows []struct {
		ItemID       uint32          `json:"itemId"`
		ProblemID    uint32          `json:"problemId"`
		QuestionType string          `json:"questionType"`
		Value        json.RawMessage `json:"value"`
	}
	// 非法 payload 容错为空
	if err := json.Unmarshal([]byte(*payload), &rows); err != nil {
		return nil
	}
	out := make([]answerPayloadRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, answerPayloadRow{
			ItemID:       r.ItemID,
			ProblemID:    r.ProblemID,
			QuestionType: r.QuestionType,
			Value:        rawJSONToCell(r.Value),
			RawValue:     r.Value,
		})
	}
	return out
}

// answerValueMap 解析答卷 payload 为 itemId → 展示值(导出行组装用;与 parseAnswerRows 同源)。
func answerValueMap(payload *string) map[uint32]string {
	rows := parseAnswerRows(payload)
	out := make(map[uint32]string, len(rows))
	for _, r := range rows {
		out[r.ItemID] = r.Value
	}
	return out
}

// rawJSONToCell 答卷值 → 单元格文本(字符串去引号;数组逗号连接;其余原文)。
// C 端 payload 的 value 以字符串承载 JSON(存量双重编码),对内层 JSON 字符串/数组限深展开(≤2 层防环)。
func rawJSONToCell(raw json.RawMessage) string {
	return rawJSONToCellDepth(raw, 0)
}

// rawJSONToCellDepth 带深度的单元格解码(depth 达 2 停止展开)。
func rawJSONToCellDepth(raw json.RawMessage, depth int) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		// 内层仍是合法 JSON 字符串/数组(双重编码兜底):限深递归展开
		trimmed := strings.TrimSpace(s)
		if depth < 2 && len(trimmed) > 0 && (trimmed[0] == '"' || trimmed[0] == '[') && json.Valid([]byte(trimmed)) {
			return rawJSONToCellDepth(json.RawMessage(trimmed), depth+1)
		}
		return s
	}
	var arr []any
	if err := json.Unmarshal(raw, &arr); err == nil {
		parts := make([]string, 0, len(arr))
		for _, v := range arr {
			parts = append(parts, fmt.Sprintf("%v", v))
		}
		return strings.Join(parts, ",")
	}
	return string(raw)
}

// resultCell 检测结果 → 单元格文本(缺测带原因;数值去尾零;无行"—")。
func resultCell(row *ent.TestResult) string {
	if row == nil {
		return "—"
	}
	// 缺测标注
	if row.IsMissing {
		return "缺测(" + missingReasonCN(string(row.MissingReason)) + ")"
	}
	if row.ValueNum != nil {
		return strconv.FormatFloat(*row.ValueNum, 'f', -1, 64)
	}
	if row.ValueStr != "" {
		return row.ValueStr
	}
	return "—"
}

// missingReasonCN 缺测原因中文文案。
func missingReasonCN(reason string) string {
	switch reason {
	case "REFUSED":
		return "受试者拒测"
	case "DEVICE_FAULT":
		return "设备故障"
	case "OTHER":
		return "其他"
	default:
		return "未知"
	}
}

// genderCN 性别中文文案。
func genderCN(g string) string {
	switch g {
	case "MALE":
		return "男"
	case "FEMALE":
		return "女"
	default:
		return "未知"
	}
}

// boolCN 三态布尔文案(nil=—)。
func boolCN(b *bool) string {
	if b == nil {
		return "—"
	}
	if *b {
		return "是"
	}
	return "否"
}

// timeCell 时间单元格(nil=—,北京时间格式)。
func timeCell(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return t.Format("2006-01-02 15:04:05")
}

// buildExportRow 单受试记录 → 一整行单元格(列序与 buildExportColumns 严格一致)。
func buildExportRow(sub *ent.Subject, cols *exportColumns, answer *ent.SubjectAnswer, results []*ent.TestResult) []any {
	row := make([]any, 0, cols.totalColumns())
	// 基础信息组
	age := "—"
	if sub.Age != nil {
		age = strconv.FormatUint(uint64(*sub.Age), 10)
	}
	name := sub.Name
	if name == "" {
		name = "—"
	}
	phone := sub.Phone
	if phone == "" {
		phone = "—"
	}
	row = append(row, sub.SubjectNo, name, age, genderCN(string(sub.Gender)), phone,
		boolCN(sub.AcceptFollowUp), timeCell(sub.ScreenedAt))
	// 问卷组:题目列(按挂载条目对位)
	var av map[uint32]string
	if answer != nil {
		av = answerValueMap(answer.AnswersPayload)
	}
	for _, qc := range cols.QueItems {
		if v, ok := av[qc.ItemID]; ok && v != "" {
			row = append(row, v)
		} else {
			row = append(row, "—")
		}
	}
	// 检测列(耳科归问卷组后依序展开)
	byItem := map[uint32]*ent.TestResult{}
	for _, r := range results {
		byItem[r.ItemID] = r
	}
	for _, it := range cols.TestItems {
		row = append(row, resultCell(byItem[it.ID]))
	}
	// 占位四组恒"—"
	for _, g := range placeholderGroups {
		for range g.Headers {
			row = append(row, "—")
		}
	}
	return row
}

// mergeActivityFilter 合成 worker 查询条件:filter 快照 JSON 强制覆盖场次键(防越场次导出)。
func mergeActivityFilter(filterJSON *string, activityCode string) string {
	m := map[string]any{}
	// 快照非法/为空容错为空集
	if filterJSON != nil && strings.TrimSpace(*filterJSON) != "" {
		_ = json.Unmarshal([]byte(*filterJSON), &m)
	}
	// 场次键强制覆盖(两种键形态一并归一)
	delete(m, "activity_code__eq")
	m["activity_code"] = activityCode
	out, err := json.Marshal(m)
	if err != nil {
		return fmt.Sprintf(`{"activity_code":%q}`, activityCode)
	}
	return string(out)
}

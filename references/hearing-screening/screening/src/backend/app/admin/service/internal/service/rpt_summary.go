package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
)

// 本文件为报告汇总装配器(计划 805779 任务 0005,PRD §5.3/RPT-R32/R33):
// 一份装配两个出口——GetSummary 接口实时视图与 PDF 渲染快照消费同一 ReportSummaryData;
// 全部取数走批量/单次查询,禁循环逐条查库(GLOBAL 红线)。

// RptSummaryBundle 装配产物(渲染结构 + 结论快照 + 受试记录实体)。
type RptSummaryBundle struct {
	Data    *ReportSummaryData     // 渲染/详情共用结构(Header.Version/GeneratedAt 由调用方回填)
	Verdict *RptConclusionSnapshot // 结论快照(worker 落列/详情 verdict 展示)
	Subject *ent.Subject           // 受试记录实体(worker 键名/状态推进复用)
}

// RptSummaryAssembler 报告汇总装配器(依赖仓储只读复用,设计 §3.5)。
type RptSummaryAssembler struct {
	log *log.Helper

	subjectRepo  *data.SubjectRepo
	activityRepo *data.ActivityRepo
	answerRepo   *data.SubjectAnswerRepo
	resultRepo   *data.TestResultRepo
	deviceRepo   *data.DeviceFileRepo
	queItemRepo  *data.QuestionnaireItemRepo
	problemRepo  *data.ProblemRepo

	configProvider ReportConfigProvider
}

// NewRptSummaryAssembler 构造装配器(构造函数豁免 ≤4 参数红线,对齐 DatTestResultService 决策)。
// D-09:结构化检测结果分组退出报告出口,测试组合/条目/类型三仓储依赖随之移除。
func NewRptSummaryAssembler(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	activityRepo *data.ActivityRepo,
	answerRepo *data.SubjectAnswerRepo,
	resultRepo *data.TestResultRepo,
	deviceRepo *data.DeviceFileRepo,
	queItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
) *RptSummaryAssembler {
	return &RptSummaryAssembler{
		log:            ctx.NewLoggerHelper("rpt/summary"),
		subjectRepo:    subjectRepo,
		activityRepo:   activityRepo,
		answerRepo:     answerRepo,
		resultRepo:     resultRepo,
		deviceRepo:     deviceRepo,
		queItemRepo:    queItemRepo,
		problemRepo:    problemRepo,
		configProvider: NewDefaultReportConfigProvider(),
	}
}

// BuildSummary 装配三部分 + 结论(实时读库;某部分无数据置 nil,出口渲染"暂无数据")。
func (a *RptSummaryAssembler) BuildSummary(ctx context.Context, subjectID uint32) (*RptSummaryBundle, error) {
	// 受试记录必须存在
	subj, err := a.subjectRepo.GetEntityAdmin(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	if subj == nil {
		return nil, adminV1.ErrorNotFound("受试记录不存在")
	}
	// 检测结果一次取全(D-09 起仅作筛查结论判定输入,不再进报告展示,RD-10)
	results, err := a.resultRepo.ListBySubject(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	data := &ReportSummaryData{
		Header:  a.buildHeader(ctx, subj),
		Subject: buildSubjectSection(subj),
	}
	if data.Survey, err = a.buildSurveySection(ctx, subj); err != nil {
		return nil, err
	}
	if data.Test, err = a.buildTestSection(ctx, subj.ID); err != nil {
		return nil, err
	}
	// 结论:阈值仅经 Provider 取用(RD-01);D-09 起结论不进出口,仅随 bundle 交 worker 落列(RPT-R36/R41)
	verdict := computeRptVerdict(results, a.configProvider.Thresholds())
	// 左右耳 PTA 数值填入报告(客观数值,非判定结论;复用 verdict 同一取数函数)
	data.PTA = buildPTASection(results)
	return &RptSummaryBundle{Data: data, Verdict: verdict, Subject: subj}, nil
}

// buildPTASection 装配左右耳 PTA 展示串(四频均值;任一耳有值即返回,双耳均无值返回 nil)。
func buildPTASection(results []*ent.TestResult) *ReportPTAData {
	idx := buildRptResultIndex(results)
	ptaR, ptaL := ptaOf(results, idx, "R"), ptaOf(results, idx, "L")
	if ptaR == nil && ptaL == nil {
		return nil
	}
	sec := &ReportPTAData{}
	if ptaR != nil {
		sec.RightPTA = formatAudiogramNumber(*ptaR)
	}
	if ptaL != nil {
		sec.LeftPTA = formatAudiogramNumber(*ptaL)
	}
	return sec
}

// buildHeader 抬头装配(活动缺失/已删时回退场次编码,不阻断报告)。
func (a *RptSummaryAssembler) buildHeader(ctx context.Context, subj *ent.Subject) ReportHeaderData {
	h := ReportHeaderData{
		ActivityName: subj.ActivityCode,
		SessionRange: "—",
		PlaceName:    "—",
		SubjectNo:    subj.SubjectNo,
	}
	// 活动 ID 缺失(存量灰度数据)直接回退
	if subj.ActivityID == nil {
		return h
	}
	act, err := a.activityRepo.GetEntity(ctx, *subj.ActivityID)
	if err != nil || act == nil {
		// 活动不可达仅记警告,抬头回退编码(报告不因活动归档失败)
		a.log.Warnf("load activity %d for report header failed", *subj.ActivityID)
		return h
	}
	h.ActivityName = dashIfEmpty(trans.StringValue(act.Name))
	h.SessionRange = act.StartDate.Format("2006.01.02") + " — " + act.EndDate.Format("2006.01.02")
	h.PlaceName = dashIfEmpty(trans.StringValue(act.PlaceName))
	return h
}

// buildSubjectSection 受试信息装配(五个可选字段保留缺失语义,RD-16)。
func buildSubjectSection(subj *ent.Subject) ReportSubjectData {
	return ReportSubjectData{
		SubjectNo:      subj.SubjectNo,
		Name:           emptyIfBlank(subj.Name),
		Age:            fmtAgeCN(subj.Age),
		Gender:         fmtGenderCN(subj.Gender),
		Phone:          emptyIfBlank(subj.Phone),
		AcceptFollowUp: fmtBoolCN(subj.AcceptFollowUp),
		ScreenedAt:     fmtTimeCN(subj.ScreenedAt),
	}
}

// buildSurveySection 问卷信息装配(答卷快照逐题+计分;无答卷返回 nil=暂无数据)。
func (a *RptSummaryAssembler) buildSurveySection(ctx context.Context, subj *ent.Subject) (*ReportSurveyData, error) {
	ans, err := a.answerRepo.GetBySubjectAndQuestionnaire(ctx, subj.ID, subj.QuestionnaireID)
	if err != nil {
		return nil, err
	}
	// 无答卷:空态
	if ans == nil {
		return nil, nil
	}
	// 题干索引复用共享实现(与 DAT 行数据同链路)
	titles, err := buildAnswerTitleIndexWith(ctx, a.queItemRepo, a.problemRepo, map[uint32]*ent.SubjectAnswer{subj.ID: ans})
	if err != nil {
		return nil, err
	}
	out := &ReportSurveyData{
		TotalScore: strconv.FormatInt(ans.TotalScore, 10),
		LevelName:  dashIfEmpty(trans.StringValue(ans.LevelName)),
		Advice:     dashIfEmpty(trans.StringValue(ans.Advice)),
	}
	// 逐题:题干解析链 + 作答原文
	for _, row := range parseAnswerRows(ans.AnswersPayload) {
		out.Items = append(out.Items, ReportQAItem{Title: titles.titleFor(row), Value: dashIfEmpty(row.Value), Label: resolveCellLabel(row, titles)})
	}
	return out, nil
}

// buildTestSection XML 数据详情装配(D-09:文件分节 + 逐 Action 解析明细;无明细返回 nil=暂无数据)。
func (a *RptSummaryAssembler) buildTestSection(ctx context.Context, subjectID uint32) (*ReportTestData, error) {
	files, err := a.deviceRepo.ListBySubjectRecord(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	// 无关联文件:整章节空态
	if len(files) == 0 {
		return nil, nil
	}
	// 解析结果按文件 ID 集一次批量取全(禁循环逐文件查库,GLOBAL 红线/RPT-R32)
	actionsByFile, err := a.deviceRepo.ListActionsByFileIDs(ctx, deviceFileIDsOf(files))
	if err != nil {
		return nil, err
	}
	sections, issues := foldXmlFileSections(files, actionsByFile)
	logOtoscopyParseIssues(a.log, ctx, issues)
	// 全部文件无解析结果:整章节空态
	if len(sections) == 0 {
		return nil, nil
	}
	return &ReportTestData{Files: sections}, nil
}

// deviceFileIDsOf 提取文件 ID 集(批量取解析结果用)。
func deviceFileIDsOf(files []*ent.DeviceFile) []uint32 {
	ids := make([]uint32, 0, len(files))
	for _, f := range files {
		ids = append(ids, f.ID)
	}
	return ids
}

// foldXmlFileSections 纯组装:逐文件成节,节内逐 Action 归一化(无 Action 的文件不成节)。
func foldXmlFileSections(
	files []*ent.DeviceFile,
	actionsByFile map[uint32][]*ent.DeviceFileAction,
) ([]ReportXmlFile, []OtoscopyParseIssue) {
	sections := make([]ReportXmlFile, 0, len(files))
	issues := make([]OtoscopyParseIssue, 0)
	imageCount := 0
	for _, f := range files {
		section, current := foldXmlFileSection(f, actionsByFile[f.ID], maxOtoscopyImages-imageCount)
		issues = append(issues, current...)
		if section != nil {
			imageCount += otoscopyImageCount(section.Otoscopy)
			sections = append(sections, *section)
		}
	}
	return sections, issues
}

// foldXmlFileSection 单次遍历 Action，分别归入耳镜图文或通用表格。
func foldXmlFileSection(
	file *ent.DeviceFile,
	actions []*ent.DeviceFileAction,
	imageLimit int,
) (*ReportXmlFile, []OtoscopyParseIssue) {
	if file == nil || len(actions) == 0 {
		return nil, nil
	}
	section := newReportXmlFile(file)
	builder := newOtoscopyReportBuilder(file, imageLimit)
	for _, action := range actions {
		// 耳镜与 JournalEntry 只进入共享耳镜模型。
		if action != nil && (isJournalEntryAction(action) || isVideoOtoscopyAction(action)) {
			builder.consumeAction(action)
			continue
		}
		if action != nil {
			section.Actions = append(section.Actions, buildXmlActionDetail(action))
		}
	}
	report, issues := builder.finish()
	section.Otoscopy = report
	if section.Otoscopy == nil && len(section.Actions) == 0 {
		return nil, issues
	}
	return &section, issues
}

// newReportXmlFile 创建 XML 文件分节元信息。
func newReportXmlFile(file *ent.DeviceFile) ReportXmlFile {
	return ReportXmlFile{
		FileID: file.ID, FileName: file.FileName,
		DeviceName: dashIfEmpty(file.DeviceName), MeasuredAt: fmtTimeCN(&file.FileModifiedAt),
	}
}

// otoscopyImageCount 返回文件耳镜图片数量。
func otoscopyImageCount(report *screeningV1.OtoscopyReport) int {
	if report == nil {
		return 0
	}
	return len(report.Images)
}

// rptSummaryToProto 渲染结构转接口出参(单一装配两个出口,RPT-R33)。
func rptSummaryToProto(bundle *RptSummaryBundle, latestVersion string) *screeningV1.RptReportSummary {
	d := bundle.Data
	out := &screeningV1.RptReportSummary{
		Header: &screeningV1.RptSummaryHeader{
			ActivityName:  trans.Ptr(d.Header.ActivityName),
			SessionRange:  trans.Ptr(d.Header.SessionRange),
			PlaceName:     trans.Ptr(d.Header.PlaceName),
			SubjectNo:     trans.Ptr(d.Header.SubjectNo),
			JourneyStatus: trans.Ptr(string(bundle.Subject.JourneyStatus)),
			LatestVersion: trans.Ptr(latestVersion),
		},
		Subject: subjectToProto(d.Subject),
	}
	out.Survey = surveyToProto(d.Survey)
	out.Test = testToProto(d.Test)
	return out
}

// subjectToProto 受试信息转 proto(空的可选展示字段保持 optional 缺失)。
func subjectToProto(s ReportSubjectData) *screeningV1.RptSummarySubject {
	return &screeningV1.RptSummarySubject{
		SubjectNo:      trans.Ptr(s.SubjectNo),
		Name:           optionalDisplayString(s.Name),
		Age:            optionalDisplayString(s.Age),
		Gender:         optionalDisplayString(s.Gender),
		Phone:          optionalDisplayString(s.Phone),
		AcceptFollowUp: optionalDisplayString(s.AcceptFollowUp),
		ScreenedAt:     trans.Ptr(s.ScreenedAt),
	}
}

// surveyToProto 问卷章节转 proto(nil 透传=暂无数据)。
func surveyToProto(s *ReportSurveyData) *screeningV1.RptSummarySurvey {
	if s == nil {
		return nil
	}
	out := &screeningV1.RptSummarySurvey{
		TotalScore: trans.Ptr(s.TotalScore),
		LevelName:  trans.Ptr(s.LevelName),
		Advice:     trans.Ptr(s.Advice),
	}
	for _, qa := range s.Items {
		out.Items = append(out.Items, &screeningV1.RptSummaryQaItem{Title: trans.Ptr(qa.Title), Value: trans.Ptr(qa.Value), Label: trans.Ptr(qa.Label)})
	}
	return out
}

// testToProto XML 数据详情章节转 proto(nil 透传=暂无数据)。
func testToProto(t *ReportTestData) *screeningV1.RptSummaryTest {
	if t == nil {
		return nil
	}
	out := &screeningV1.RptSummaryTest{}
	// 逐文件分节
	for _, f := range t.Files {
		pf := &screeningV1.RptSummaryXmlFile{
			DeviceFileId: trans.Ptr(f.FileID),
			FileName:     trans.Ptr(f.FileName),
			DeviceName:   trans.Ptr(f.DeviceName),
			MeasuredAt:   trans.Ptr(f.MeasuredAt),
			Otoscopy:     f.Otoscopy,
		}
		for _, action := range f.Actions {
			pf.Actions = append(pf.Actions, xmlActionToProto(action))
		}
		out.Files = append(out.Files, pf)
	}
	return out
}

// xmlActionToProto 单个测量 Action 明细转 proto。
func xmlActionToProto(action ReportXmlAction) *screeningV1.RptSummaryXmlAction {
	out := &screeningV1.RptSummaryXmlAction{
		CategoryName: trans.Ptr(action.CategoryName),
		DataType:     trans.Ptr(action.DataType),
		ActionTime:   trans.Ptr(action.ActionTime),
		Note:         trans.Ptr(action.Note),
		Audiogram:    action.Audiogram,
	}
	for _, table := range action.Tables {
		out.Tables = append(out.Tables, xmlTableToProto(table))
	}
	return out
}

// xmlTableToProto 明细表格转 proto(行以 message 包裹:proto3 无二维数组)。
func xmlTableToProto(table ReportXmlTable) *screeningV1.RptSummaryXmlTable {
	out := &screeningV1.RptSummaryXmlTable{
		Title:   trans.Ptr(table.Title),
		Headers: table.Headers,
	}
	for _, row := range table.Rows {
		out.Rows = append(out.Rows, &screeningV1.RptSummaryXmlRow{Cells: row})
	}
	return out
}

// ==================== 展示格式化助手 ====================

// optionalDisplayString 非空展示串转 optional 指针。
func optionalDisplayString(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return trans.Ptr(s)
}

// emptyIfBlank 空白业务值归一为空串，保留“字段缺失”语义。
func emptyIfBlank(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// dashIfEmpty 空串置"—"(缺失展示口径)。
func dashIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// fmtAgeCN 年龄展示(nil 保留缺失；0 是有效值)。
func fmtAgeCN(age *uint32) string {
	if age == nil {
		return ""
	}
	return fmt.Sprintf("%d", *age)
}

// fmtGenderCN 性别中文展示。
func fmtGenderCN(g entsubject.Gender) string {
	switch g {
	case entsubject.GenderMale:
		return "男"
	case entsubject.GenderFemale:
		return "女"
	default:
		return ""
	}
}

// fmtBoolCN 三态布尔展示(nil 保留缺失；false 是有效值)。
func fmtBoolCN(b *bool) string {
	if b == nil {
		return ""
	}
	if *b {
		return "是"
	}
	return "否"
}

// fmtTimeCN 时间展示串(BR-07 北京时间:统一转本地时区,库内 UTC 不得直出;NULL/零值→"—")。
func fmtTimeCN(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "—"
	}
	return t.In(time.Local).Format("2006-01-02 15:04:05")
}

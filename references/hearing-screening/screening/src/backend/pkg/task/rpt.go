package task

const (
	// RptGenerateTaskType RPT 报告生成异步任务类型(完成检测自动触发/主办方手动触发,计划 805779)
	RptGenerateTaskType = "rpt:generate"
)

// RptGenerateTaskData RPT 报告生成任务载荷。
// ReportId=0 表自动首版(worker 建行,DR-04 已有版本 no-op);>0 表手动生成/重试的既有 GENERATING 行。
type RptGenerateTaskData struct {
	SubjectId uint32 `json:"subjectId"` // 受试记录 ID
	ReportId  uint32 `json:"reportId"`  // 报告记录 ID(0=自动首版)
}

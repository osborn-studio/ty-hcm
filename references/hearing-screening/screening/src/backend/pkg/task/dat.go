package task

const (
	// DatBackfillTaskType DAT 设备回填异步任务类型(文件关联/重解析/绑定补回填触发)
	DatBackfillTaskType = "dat:backfill"

	// DatExportTaskType DAT 检测数据导出异步任务类型
	DatExportTaskType = "dat:export"

	// DatExportCleanupTaskType DAT 导出产物 30 天清理周期任务类型(low 队列,每日)
	DatExportCleanupTaskType = "dat:export_cleanup"
)

// DatBackfillTaskData DAT 设备回填任务载荷
type DatBackfillTaskData struct {
	FileId uint32 `json:"fileId"` // 已关联的设备文件记录 ID
}

// DatExportTaskData DAT 导出任务载荷
type DatExportTaskData struct {
	TaskId uint32 `json:"taskId"` // sys_dat_export_tasks 任务行 ID
}

// DatExportCleanupTaskData DAT 导出清理任务载荷(无参数,保留结构便于演进)
type DatExportCleanupTaskData struct{}

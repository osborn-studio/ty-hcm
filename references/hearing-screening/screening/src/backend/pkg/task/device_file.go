package task

const (
	// DeviceFileParseTaskType 设备文件解析异步任务类型
	DeviceFileParseTaskType = "device_file:parse"
)

// DeviceFileParseTaskData 设备文件解析任务载荷
type DeviceFileParseTaskData struct {
	FileId uint32 `json:"fileId"` // 设备文件记录 ID
}

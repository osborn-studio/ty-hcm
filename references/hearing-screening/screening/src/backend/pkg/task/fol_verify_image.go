package task

// FolVerifyImageTaskType 核销码二维码图片异步生成任务类型（FOL-R06，Asynq）。
const FolVerifyImageTaskType = "fol:verify-code-image"

// FolVerifyImageTaskData 核销码图片任务载荷。
type FolVerifyImageTaskData struct {
	SubjectRecordId uint32 `json:"subjectRecordId"` // 受试记录 ID（图片对象键 + 回写主键）
	VerifyCode      string `json:"verifyCode"`      // 核销码明文（二维码内容）
}

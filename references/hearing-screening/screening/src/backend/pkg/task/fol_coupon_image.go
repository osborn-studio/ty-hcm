package task

// FolCouponImageTaskType 券核销码二维码图片异步生成任务类型（CV-R12，Asynq）。
const FolCouponImageTaskType = "fol:coupon-code-image"

// FolCouponImageTaskData 券码图片任务载荷。
type FolCouponImageTaskData struct {
	CouponIssueId uint32 `json:"couponIssueId"` // 券发放记录 ID（图片对象键 + 回写主键）
	VerifyCode    string `json:"verifyCode"`    // 券核销码明文（渲染时包类型标签 JSON）
}

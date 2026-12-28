// 送审和批准从同一份已核安排、资料计划及异议状态判定。
package perstore

// EntrySubmission 只接收主库锁内事实，不接受页面给定的确认标志。
type EntrySubmission struct {
	Plan         EntryPlan // 共用资料差异与当前工作范围
	Stage        string    // 当前办理步骤
	Mode         string    // 本人或代录
	Arrangements bool      // 岗位、上级、工资组及地点均有效
	ArrivalIssue bool      // 尚未排除的现场异议
}

// Ready 同名、逐项核验和独立审批资格另由正式审批链各核一次。
func (s EntrySubmission) Ready() bool {
	if !s.Arrangements || s.ArrivalIssue || s.Mode != "SELF" && s.Mode != "PROXY" || s.Plan.Stage != s.Stage || s.Plan.Reconfirm {
		return false
	}
	switch s.Stage {
	case "VERIFY", "RETURNED":
		return s.Plan.MaySubmit
	case "PENDING", "APPROVING", "ARRIVAL":
		return true
	}
	return false
}

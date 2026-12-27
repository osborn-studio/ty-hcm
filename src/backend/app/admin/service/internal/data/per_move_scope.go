// 未立单的工作异动也进入与原单审批相同的账号及企业锁。
package data

// MoveScope 仅用于查键，工作号所属企业、门店和版本仍须在锁内核准。
func MoveScope(job string) *PERApprovalScope { return &PERApprovalScope{moveJob: job} }

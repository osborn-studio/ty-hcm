// 原离职替代的核查只读当前执行，封存与新单批准须另在同一事务办理。
package flow

// ExitExecutionProof 由原离职锁内的批准依据、指令和历次查证结果构成。
type ExitExecutionProof struct {
	Business      string    // 冻结业务类别，不能借异动或离职改动替代原单。
	RevisionID    int64     // 当前批准修订。
	ExecutionID   int64     // 原单唯一执行记录。
	Generation    int64     // 有效指令代次。
	BlockID       int64     // 当前阻碍证明，待生效时为零。
	BasisDigest   string    // 含最新改期和代次的有效依据摘要。
	Original      Execution // 该修订的当前指令。
	Result        Receipt   // 原尝试的权威核实结果。
	ClosedThrough int32     // 已连续封止的最高尝试号。
	Unapplied     bool      // 查实未生效且无其他在途或重复办理。
}

// CheckedBy 复用人事执行的原单、回避与未办核查，尚未申请时不构造批准或终止命令。
func (v ExitExecutionProof) CheckedBy(employee string, reviewer Actor, principal string) bool {
	e := v.Original
	if v.Business != "EXIT" || !e.valid() || e.TerminateCommandID != 0 || !present(employee, 64) || !reviewer.valid() {
		return false
	}
	// 待生效或执行受阻均须与同代凭证相符，结果未知只允许原指令回查。
	k := personnelExecutionBasis{
		RevisionID: v.RevisionID, ExecutionID: v.ExecutionID, Generation: v.Generation,
		Business: v.Business, BlockID: v.BlockID, BasisDigest: v.BasisDigest, Actor: reviewer, PrincipalKey: principal,
	}
	p := personnelExecutionReview{
		Current: k, EmployeeKey: employee, Result: v.Result, Unapplied: v.Unapplied, ClosedThrough: v.ClosedThrough,
	}
	return k.validFor(e.Identity.HandlerCode) && p.closable(e) && p.unapplied(e)
}

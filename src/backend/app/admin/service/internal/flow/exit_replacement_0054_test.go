// 替代只能使用原离职执行的核实结果，不执行通用终止。
package flow

import "testing"

// exitProof0054 沿用第0017卡的合成指令、同代凭证和已封旧尝试。
func exitProof0054() ExitExecutionProof {
	e, p := personnelStage("BLOCKED")
	// 只把业务换成原离职，受阻凭证与执行上查得的未生效结果保持一致。
	return ExitExecutionProof{
		Business: "EXIT", RevisionID: p.Current.RevisionID, ExecutionID: p.Current.ExecutionID,
		Generation: p.Current.Generation, BlockID: p.Current.BlockID, BasisDigest: p.Current.BasisDigest,
		Original: e, Result: p.Result, ClosedThrough: p.ClosedThrough, Unapplied: p.Unapplied,
	}
}

// TestPER0054UnappliedExit 仅原单已核清且还能依法封存时可进入替代资格核查。
func TestPER0054UnappliedExit(t *testing.T) {
	v := exitProof0054()
	reviewer := distinct(4, "reviewer")
	if !v.CheckedBy("employee", reviewer, "") {
		t.Fatal("原离职的两次旧尝试均已封止")
	}
	// 设计15.3允许待生效原离职，零次投递也必须核明确未办理。
	v.Original, _ = personnelSample("EXIT", "REPLACE")
	v.BlockID, v.ClosedThrough, v.Result = 0, 0, Receipt{}
	if !v.CheckedBy("employee", reviewer, "") {
		t.Fatal("尚未投递的已批原离职应允许独立核实")
	}
	v.Unapplied = false
	if v.CheckedBy("employee", reviewer, "") {
		t.Fatal("不能只凭零次尝试推定未办")
	}
}

// TestPER0054RejectWrongEvidence 其他修订的证据或缺失的封止记录都不能作为替代依据。
func TestPER0054RejectWrongEvidence(t *testing.T) {
	cases := map[string]func(*ExitExecutionProof){
		"审批改动":   func(v *ExitExecutionProof) { v.Business = "AMEND" },
		"已批异动":   func(v *ExitExecutionProof) { v.Business = "MOVE" },
		"入职处理方":  func(v *ExitExecutionProof) { v.Original.Identity.HandlerCode = "PER_ENTRY" },
		"失效代次":   func(v *ExitExecutionProof) { v.Generation = 0 },
		"缺失阻碍":   func(v *ExitExecutionProof) { v.BlockID = 0 },
		"正在回查":   func(v *ExitExecutionProof) { v.Original.State = "CHECKING" },
		"已有封存命令": func(v *ExitExecutionProof) { v.Original.TerminateCommandID = 11 },
		// 原指令、尝试和封止凭证缺一不可。
		"没有核实": func(v *ExitExecutionProof) { v.Unapplied = false },
		"另一指令": func(v *ExitExecutionProof) { v.Result.Identity.InstructionKey = "other" },
		"尝试缺口": func(v *ExitExecutionProof) { v.ClosedThrough-- },
		"缺少封止": func(v *ExitExecutionProof) { v.Result.Sealed = false },
		"已办理":  func(v *ExitExecutionProof) { v.Original.ResultRef = "done" },
		"结果不明": func(v *ExitExecutionProof) { v.Result.Outcome = "UNKNOWN" },
	}
	rejectExitProof0054(t, cases)
}

// rejectExitProof0054 每个反例单独核验，拒绝时不能推进原单。
func rejectExitProof0054(t *testing.T, cases map[string]func(*ExitExecutionProof)) {
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			v := exitProof0054()
			change(&v)
			before := v
			if v.CheckedBy("employee", distinct(4, "reviewer"), "") || v != before {
				t.Fatal("无效凭证不得放行或修改任何执行事实")
			}
		})
	}
}

// 终止已确认离职的更正只作用于更正指令，终止条件复用第 0017 卡。
package flow

import "testing"

// amendment0053 真实受阻且历次尝试均有未办成及封止凭据。
func amendment0053() (Execution, ExitAmendmentReview) {
	e, p := personnelStage("BLOCKED")
	p.Current.Business, p.Current.RootBusiness = "AMEND", "EXIT"
	p.Signed = p.Current
	p.Obstacle, e.IssueCode = "PER_IDENTITY_LOST", "PER_IDENTITY_LOST"
	return e, ExitAmendmentReview(p)
}

// TestPER0053TerminateAmendment 两种不可恢复事由只终止更正，切换原业务或遗漏旧尝试一律拒绝。
func TestPER0053TerminateAmendment(t *testing.T) {
	for _, issue := range []string{"PER_IDENTITY_LOST", "PER_BASIS_INVALID"} {
		e, p := amendment0053()
		e.IssueCode, p.Obstacle = issue, issue
		got, err := p.Terminate(e)
		if err != nil || got.State != "TERMINATED" || got.Identity != e.Identity || got.Version != e.Version+1 || got.TerminateCommandID != p.Request.CommandID {
			t.Fatalf("未正确终止更正 %+v %v", got, err)
		}
		// 已办、已终止不重复结算。
		if again, err := p.Terminate(got); err == nil || again != got {
			t.Fatal("同一次终止重复生效")
		}
	}
}

// TestPER0053CloseEvidence 查证不完整和临时失权不能退还预留，原离职亦不能被通用终止。
func TestPER0053CloseEvidence(t *testing.T) {
	for name, edit := range map[string]func(*ExitAmendmentReview){
		"原离职": func(p *ExitAmendmentReview) {
			p.Current.Business, p.Current.RootBusiness = "EXIT", ""
			p.Signed = p.Current
		},
		"其他原单":   func(p *ExitAmendmentReview) { p.Current.RootBusiness = "MOVE"; p.Signed = p.Current },
		"未证明未办":  func(p *ExitAmendmentReview) { p.Unapplied = false },
		"旧尝试未全关": func(p *ExitAmendmentReview) { p.ClosedThrough-- },
		"缺封止":    func(p *ExitAmendmentReview) { p.Result.Sealed = false },
		// 结果未明和证据不能沿用时必须另行查证。
		"未知":   func(p *ExitAmendmentReview) { p.Result.Outcome = "UNKNOWN" },
		"临时失权": func(p *ExitAmendmentReview) { p.Request.Permanent = false },
		"未独立":  func(p *ExitAmendmentReview) { p.Excluded = []string{p.Current.Actor.PersonKey} },
		"错代":   func(p *ExitAmendmentReview) { p.Current.Generation++ },
	} {
		e, p := amendment0053()
		edit(&p)
		if got, err := p.Terminate(e); err == nil || got != e {
			t.Errorf("%s 仍然推进更正", name)
		}
	}
}

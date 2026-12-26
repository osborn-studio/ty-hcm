// 关联申请必须先从已冻结原单识别处理方，锁期判断仅接受当前已核准的实际交集。
package flow

import "testing"

// TestPER0017MissingRoot 只有关联申请标记不足以选择入职或任职处理方。
func TestPER0017MissingRoot(t *testing.T) {
	e, p := personnelSample("AMEND", "BLOCK")
	p.Obstacle, p.NewBlockID, p.Verified = "PER_DEPENDENCY", 23, true
	for _, handler := range []string{"PER_ENTRY", "PER_TERM"} {
		t.Run(handler, func(t *testing.T) {
			e.Identity.HandlerCode = handler
			rejectPersonnelResult(t, e, p)
		})
	}
}

// TestPER0017PeriodLock 原离职与其他人事执行都须核实锁期，受阻不等于已终止。
func TestPER0017PeriodLock(t *testing.T) {
	for _, business := range []string{"ENTRY", "MOVE", "TRANSFER", "EXIT"} {
		t.Run(business, func(t *testing.T) {
			e, p := personnelSample(business, "BLOCK")
			checkPER0017Period(t, e, p)
		})
	}
}

// checkPER0017Period 未核实的依据不得推进版本，登记阻碍只改状态和本次证明。
func checkPER0017Period(t *testing.T, e Execution, p personnelExecutionReview) {
	t.Helper()
	p.Obstacle, p.NewBlockID = "PER_PERIOD_LOCK", 23
	rejectPersonnelResult(t, e, p)
	p.Verified = true
	want := e
	want.State, want.IssueCode, want.EvidenceRef, want.Version = "BLOCKED", p.Obstacle, p.Request.EvidenceRef, e.Version+1
	assertPersonnelResult(t, e, p, want)
}

// TestPER0017AmendRoot 原单类别参与签署校验，同一关联改动不得由两个处理方领取。
func TestPER0017AmendRoot(t *testing.T) {
	for _, root := range []string{"ENTRY", "MOVE", "TRANSFER", "EXIT"} {
		t.Run(root, func(t *testing.T) {
			e, p := personnelSample("AMEND", "BLOCK")
			p.Current.RootBusiness = root
			p.Signed = p.Current
			right, wrong := "PER_TERM", "PER_ENTRY"
			if root == "ENTRY" {
				right, wrong = wrong, right
			}
			e.Identity.HandlerCode = right
			checkPER0017Period(t, e, p)
			checkPER0017Amendment(t, e, p, wrong)
		})
	}
}

// checkPER0017Amendment 错配、未知根、过期签署和普通单伪造根均拒绝。
func checkPER0017Amendment(t *testing.T, e Execution, p personnelExecutionReview, wrong string) {
	t.Helper()
	p.Obstacle, p.NewBlockID, p.Verified = "PER_PERIOD_LOCK", 23, true
	bad := e
	bad.Identity.HandlerCode = wrong
	rejectPersonnelResult(t, bad, p)
	p.Signed.RootBusiness = ""
	rejectPersonnelResult(t, e, p)
	for _, root := range []string{"AMEND", "ORG"} {
		p.Current.RootBusiness = root
		p.Signed = p.Current
		rejectPersonnelResult(t, e, p)
	}
	p.Current.Business = "ENTRY"
	p.Signed = p.Current
	e.Identity.HandlerCode = "PER_ENTRY"
	rejectPersonnelResult(t, e, p)
}

// TestPER0017AmendLockOnly 已核锁期可登记受阻，不可单凭锁期关闭关联申请或原离职。
func TestPER0017AmendLockOnly(t *testing.T) {
	e, p := personnelStage("BLOCKED")
	for _, root := range []string{"ENTRY", "MOVE", "TRANSFER", "EXIT"} {
		p.Current.Business, p.Current.RootBusiness = "AMEND", root
		p.Signed = p.Current
		e.Identity.HandlerCode = "PER_TERM"
		if root == "ENTRY" {
			e.Identity.HandlerCode = "PER_ENTRY"
		}
		p.Result.Identity = e.Identity
		rejectPersonnelResult(t, e, p)
	}
	p.Current.Business, p.Current.RootBusiness = "EXIT", ""
	p.Signed = p.Current
	rejectPersonnelResult(t, e, p)
}

// TestPER0017LockAfterCheck 已投递的离职和关联改动先核清旧尝试，封止证明不足不得登记受阻。
func TestPER0017LockAfterCheck(t *testing.T) {
	for _, root := range []string{"", "ENTRY", "MOVE", "TRANSFER", "EXIT"} {
		e, p := personnelStage("CHECKING")
		p.Current.Business, p.Current.RootBusiness = "AMEND", root
		if root == "" {
			p.Current.Business = "EXIT"
		}
		if root == "ENTRY" {
			e.Identity.HandlerCode = "PER_ENTRY"
		}
		p.Signed, p.Result.Identity = p.Current, e.Identity
		want := confirm(t, e, p.Result, "BLOCKED")
		want.IssueCode = p.Obstacle
		assertPersonnelResult(t, e, p, want)
		p.Result.Sealed = false
		rejectPersonnelResult(t, e, p)
	}
}

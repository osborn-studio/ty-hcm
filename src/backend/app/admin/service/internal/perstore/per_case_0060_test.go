// 启用名单以一人跨公司的全部行核对，两人须分别持有完整且当前的授权。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// openingAreas 两行和一份未列在上传中的其他在职范围。
func openingAreas() []per.ActionArea {
	return []per.ActionArea{
		{Book: 1, Company: "J", Store: "A"}, {Book: 2, Company: "Y", Store: "B"}, {Book: 1, Company: "Q", Store: "C"},
	}
}

// openingHR 仅以同一份授权已核准的业务范围为准。
func openingHR(root, action string) per.ActionAuthority {
	return per.ActionAuthority{Tenant: 1, Root: root, Action: action, Basis: "grant-" + root, Areas: openingAreas(), Salary: true}
}

// openingPair 按自然人根核双方，包括同组和同名人。
func openingPair() OpeningReview {
	return OpeningReview{Tenant: 1, Person: "p", Members: []string{"p", "peer"}, Candidates: []string{"other"},
		Handlers: []string{"past"}, Salary: true, Maker: openingHR("first", "enroll_submit"), Checker: openingHR("second", "enroll_check")}
}

// TestPER0060Scope 缺任一公司、错门店、越账套、撤权或缺调薪资格均拒绝。
func TestPER0060Scope(t *testing.T) {
	q := openingPair()
	if err := q.Authorize(openingAreas()); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*per.ActionAuthority){
		func(a *per.ActionAuthority) { a.Areas = a.Areas[:2] }, func(a *per.ActionAuthority) { a.Areas[0].Store = "B" },
		func(a *per.ActionAuthority) { a.Areas[1].Book = 1 }, func(a *per.ActionAuthority) { a.Tenant = 2 },
		func(a *per.ActionAuthority) { a.Action = "read" }, func(a *per.ActionAuthority) { a.Basis = "" },
		func(a *per.ActionAuthority) { a.Salary = false },
	} {
		// 两个人都要独立重验。
		denyOpeningActor(t, edit)
	}
}

// denyOpeningActor 分别替换经办及核对来源。
func denyOpeningActor(t *testing.T, edit func(*per.ActionAuthority)) {
	t.Helper()
	for i := 0; i < 2; i++ {
		q := openingPair()
		edit([]*per.ActionAuthority{&q.Maker, &q.Checker}[i])
		if !errors.Is(q.Authorize(openingAreas()), orgfacts.ErrForbidden) {
			t.Fatal("不合格来源放行", i)
		}
	}
}

// TestPER0060Recusal 同人换账号、借代理和曾接手的核对人均须回避。
func TestPER0060Recusal(t *testing.T) {
	for _, root := range []string{"p", "peer", "other"} {
		denyOpeningActor(t, func(a *per.ActionAuthority) { a.Root = root })
		denyOpeningActor(t, func(a *per.ActionAuthority) { a.Principal = root })
	}
	// 两份授权不能是同一人直接或间接使用。
	for _, root := range []string{"first", "past", "owner"} {
		q := openingPair()
		q.Maker.Principal = "owner"
		q.Checker.Root = root
		if q.Authorize(openingAreas()) == nil {
			t.Fatal("自审或历次经办代核")
		}
		q.Checker.Root, q.Checker.Principal = "second", root
		if q.Authorize(openingAreas()) == nil {
			t.Fatal("借委托代核")
		}
	}
}

// openingNames 同名候选两位，一人从未收图，一人有获准原件。
func openingNames() OpeningNames {
	a := OpeningCandidate{Key: "a", Root: "other", Version: 4, Photo: "NEVER"}
	b := OpeningCandidate{Key: "b", Root: "other2", Version: 2, Photo: "AVAILABLE"}
	return OpeningNames{Epoch: 4, Set: "set4", Expected: []OpeningCandidate{a, b}, Proofs: []OpeningProof{
		{Candidate: a, Epoch: 4, Set: "set4", Verdict: "DISTINCT", Evidence: 8, Reviewer: "hr", Qualified: true, Alternate: true},
		{Candidate: b, Epoch: 4, Set: "set4", Verdict: "DISTINCT", Evidence: 9, Reviewer: "hr", Qualified: true, Viewed: true},
	}}
}

// TestPER0060Names 多位同名者逐个核验，代次、全集、结论与证据不可沿用。
func TestPER0060Names(t *testing.T) {
	q := openingPair()
	q.Candidates = append(q.Candidates, "other2")
	if err := q.CheckNames(openingNames()); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*OpeningNames){
		func(n *OpeningNames) { n.Epoch++ }, func(n *OpeningNames) { n.Set = "new" },
		func(n *OpeningNames) { n.Expected[0].Version++ }, func(n *OpeningNames) { n.Proofs = n.Proofs[:1] },
		func(n *OpeningNames) { n.Proofs[0] = n.Proofs[1] }, func(n *OpeningNames) { n.Proofs[1].Verdict = "SAME" },
		func(n *OpeningNames) { n.Proofs[1].Evidence = 0 }, func(n *OpeningNames) { n.Proofs[0].Alternate = false },
		func(n *OpeningNames) { n.Proofs[1].Viewed = false }, func(n *OpeningNames) { n.Proofs[0].Qualified = false },
		func(n *OpeningNames) { n.Proofs[0].Reviewer = "other2" }, func(n *OpeningNames) { n.Proofs[1].Principal = "past" },
	} {
		// 每次只破坏一种前件。
		denyNames(t, q, change)
	}
}

// TestPER0060MissingPhoto 只有确认从未收取或已清除时才能转用核准替代凭据。
func TestPER0060MissingPhoto(t *testing.T) {
	q, n := openingPair(), openingNames()
	if q.CheckNames(n) == nil {
		t.Fatal("漏了整组回避人")
	}
	q.Candidates = append(q.Candidates, "other2")
	for _, photo := range []string{"CLEARED", "UNKNOWN", "SEALED", "AVAILABLE"} {
		n.Expected[0].Photo = photo
		n.Proofs[0].Candidate.Photo = photo
		if (q.CheckNames(n) == nil) != (photo == "CLEARED") {
			t.Fatal("替代凭据条件错误", photo)
		}
	}
}

// denyNames 每次从完整合成证明重建，防止反例互相遮蔽。
func denyNames(t *testing.T, q OpeningReview, change func(*OpeningNames)) {
	t.Helper()
	n := openingNames()
	change(&n)
	if q.CheckNames(n) == nil {
		t.Fatal("同名结论未核全")
	}
}

// TestPER0060PurgedPhoto 共用入口有清除凭据时才接受 PURGED 的替代证明。
func TestPER0060PurgedPhoto(t *testing.T) {
	q, n := openingPair(), openingNames()
	q.Candidates = append(q.Candidates, "other2")
	n.Expected[0].Photo = "PURGED"
	n.Proofs[0].Candidate.Photo = "PURGED"
	if err := q.CheckNames(n); err != nil {
		t.Fatal(err)
	}
	// 即使已有核看日志，缺少替代证明也不能放行。
	n.Proofs[0].Viewed, n.Proofs[0].Alternate = true, false
	if q.CheckNames(n) == nil {
		t.Fatal("清除依据缺失仍然放行")
	}
}

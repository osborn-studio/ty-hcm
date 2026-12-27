// 改期读侧只复用锁内核验现况并转换为既有改期判定输入。
package service

import (
	"go-wind-admin/app/admin/service/internal/directory"
)

// rescheduleVerification 资料版取 b36e 读取器，证件只保留结论与原依据日。
func rescheduleVerification(st directory.VerifyState, authority string) EntryVerification {
	owner := ReviewStamp{Member: st.Owner.Member, Binding: st.Owner.Binding, Epoch: st.Owner.Epoch,
		Actor: st.Owner.Actor, Principal: st.Owner.Principal, Authority: authority}
	v := EntryVerification{LoginUnavailable: st.LoginUnavailable, Stage: st.Stage, Mode: st.Mode, Start: st.Start,
		Version: st.Version, Owner: owner, Registration: st.Registration, Materials: st.Materials,
		DuplicateClear: st.DuplicateClear, Generations: st.Generations, Results: map[string]ItemResult{}}
	v.Answer = EntryAnswer{State: disputeState(st.Person), Disputed: st.Person.Disputed, Accepted: st.Person.Accepted}
	v.Expiry = rescheduleExpiry(st)
	for _, row := range st.Results {
		v.Results[row.Item] = rescheduleResult(row, authority)
	}
	return v
}

// rescheduleExpiry 已过期但说明通过与没有过期必须分开，缺失结论保持空值。
func rescheduleExpiry(st directory.VerifyState) ExpiryCheck {
	row := conclusionOf(st, "identity.expiry")
	if !row.Pass || st.Start == "" {
		return ExpiryCheck{}
	}
	state := "CURRENT"
	if row.Verdict == "EXPIRED" {
		state = "EXPIRED"
	}
	return ExpiryCheck{State: state, Basis: st.Start}
}

// rescheduleResult 逐项核看人、代次、证明和原始识别结论完整保留。
func rescheduleResult(row directory.VerifyConclusion, authority string) ItemResult {
	seen := ReviewStamp{Member: row.Member, Binding: row.Binding, Epoch: row.Epoch, Actor: row.Actor,
		Principal: row.Principal, Authority: authority}
	check := ItemCheck{Field: row.Item, Generation: row.Generation, SeenBy: seen, Proof: row.Proof,
		At: row.At, Recognition: row.Verdict, Verified: true, Pass: row.Pass}
	return ItemResult{ItemCheck: check, Manual: row.State != ""}
}

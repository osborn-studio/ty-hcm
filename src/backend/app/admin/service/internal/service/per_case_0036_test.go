// 代录与本人填报共用逐项核验。人工、异常、改期和换人均按本次证据处理。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// reviewHR 模拟锁内有完整原件、核卡和当面核对资格的经办人。
func reviewHR() ReviewActor {
	return ReviewActor{Member: 2, Binding: 3, Epoch: 4, Actor: "hr", Authority: "grant", Handle: true, Original: true, Card: true, Meet: true}
}

// reviewProof 核看记录独立于当前操作人，必须核同一人和字段代次。
func reviewProof(key string) ItemCheck {
	return ItemCheck{Field: key, Generation: 1, SeenBy: reviewHR().Stamp(), Proof: 8, At: time.Date(2028, 2, 24, 2, 0, 0, 0, time.UTC),
		Recognition: "MATCH", Pass: true, Verified: true}
}

// verifySample 首次待核验尚无任何通过项。
func verifySample() EntryVerification {
	return EntryVerification{Stage: "VERIFY", Mode: "PROXY", Start: "2028-02-24", ValidThrough: "2028-02-25", Version: 1, Owner: reviewHR().Stamp(), DuplicateClear: true}
}

// verifiedSample 代录 HR 可以自己逐项核验。
func verifiedSample(t *testing.T) EntryVerification {
	v := verifySample()
	require.False(t, v.Ready())
	for _, key := range v.Items() {
		require.NoError(t, v.Check(reviewHR(), reviewProof(key)))
	}
	require.True(t, v.Ready())
	return v
}

// TestPER0036Impact 换图、改名、改号码都只重做相关项，旧的当面和本人确认一并撤销。
func TestPER0036Impact(t *testing.T) {
	for field, affected := range map[string][]string{
		"name":           {"name", "identity.photo", "bank.holder", "bank.number", "identity.number"},
		"identity.photo": {"identity.kind", "identity.photo", "identity.number", "identity.expiry", "name"},
		"bank.name":      {"bank.number", "bank.holder", "bank.photo"}, "bank.photo": {"bank.name", "bank.photo", "bank.holder", "bank.number"},
		"identity.number": {"identity.photo", "identity.number", "identity.expiry"},
	} {
		v := verifiedSample(t)
		// 未受影响的核验仍保留原人和时间。
		checkChanged(t, &v, field)
		for _, key := range affected {
			require.NotContains(t, v.Results, key)
		}
		require.Error(t, v.Check(reviewHR(), reviewProof(field)))
		if field == "name" || field == "identity.number" {
			require.False(t, v.DuplicateClear)
		}
	}
}

// checkChanged 原手机号核验独立于证件和卡。
func checkChanged(t *testing.T, v *EntryVerification, key string) {
	old := v.Results["phone"]
	require.NoError(t, v.Changed([]string{key}))
	require.False(t, v.Ready())
	require.Equal(t, old, v.Results["phone"])
}

// TestPER0036Expiry 变更日期重核有效期，旧结论不能覆盖到期后的说明。
func TestPER0036Expiry(t *testing.T) {
	v := verifiedSample(t)
	require.NoError(t, v.Reschedule("2028-02-26"))
	require.False(t, v.Ready())
	require.True(t, v.Expired())
	require.Contains(t, v.Results, "identity.number")
	p := reviewProof("identity.expiry")
	require.Error(t, v.Check(reviewHR(), p))
	// 按新入职日出具过期说明。
	p.Generation++
	require.Error(t, v.Check(reviewHR(), p))
	p.Explanation = "已核补办凭据"
	require.NoError(t, v.Check(reviewHR(), p))
	require.True(t, v.Ready())
	require.NoError(t, v.Reschedule("2028-02-25"))
	require.False(t, v.Expired())
	require.Error(t, v.Reschedule("2027-02-29"))
}

// TestPER0036Manual 自动提示不能替代逐项人工核看，真实异人卡必须退。
func TestPER0036Manual(t *testing.T) {
	for _, kind := range []string{"DIFFERENCE", "BLURRED", "UNNAMED", "EXPIRED"} {
		v := verifySample()
		p := reviewProof("bank.holder")
		if kind == "EXPIRED" {
			p = reviewProof("identity.expiry")
		}
		// 说明和本人核实只有各自符合要求时才能通过。
		p.Recognition = kind
		require.Error(t, v.Check(reviewHR(), p))
		p.Explanation = "已向本人核原件"
		if kind == "UNNAMED" {
			require.Error(t, v.Check(reviewHR(), p))
			p.OwnerConfirmed = true
		}
		require.NoError(t, v.Check(reviewHR(), p))
	}
	assertWrongOwner(t)
}

// assertWrongOwner 即使填写原因也不能把非本人的卡核成通过。
func assertWrongOwner(t *testing.T) {
	v := verifySample()
	p := reviewProof("bank.holder")
	p.OtherOwner, p.OwnerConfirmed, p.Explanation = true, true, "已核实"
	require.Error(t, v.Check(reviewHR(), p))
	p.Pass, p.Explanation = false, ""
	require.Error(t, v.Check(reviewHR(), p))
	p.Explanation = "请换本人卡"
	require.NoError(t, v.Check(reviewHR(), p))
	require.False(t, v.Ready())
	require.Equal(t, "请换本人卡", v.Returns()["bank.holder"])
}

// TestPER0036Unavailable 识别不可用时逐项人工通过；查看记录不得换人、换绑或改代理复用。
func TestPER0036Unavailable(t *testing.T) {
	v := verifySample()
	for _, key := range v.Items() {
		p := reviewProof(key)
		p.Recognition = "UNAVAILABLE"
		require.NoError(t, v.Check(reviewHR(), p))
		require.True(t, v.Results[key].Manual)
	}
	require.True(t, v.Ready())
	// 核看不是布尔开关，必须绑定当前实际核验者。
	for _, edit := range []func(*ReviewActor){
		func(a *ReviewActor) { a.Actor = "other" }, func(a *ReviewActor) { a.Epoch++ }, func(a *ReviewActor) { a.Binding++ },
		func(a *ReviewActor) { a.Authority = "renew" }, func(a *ReviewActor) { a.Card = false }, func(a *ReviewActor) { a.Original = false },
		func(a *ReviewActor) { a.Principal = "renew" }, func(a *ReviewActor) { a.Handle = false },
	} {
		assertReviewChanged(t, edit)
	}
}

// assertReviewChanged 即使接手者已有完整授权也需要自己重新核对。
func assertReviewChanged(t *testing.T, edit func(*ReviewActor)) {
	v := verifySample()
	a := reviewHR()
	edit(&a)
	v.Owner = a.Stamp()
	require.Error(t, v.Check(a, reviewProof("bank.photo")))
	require.Empty(t, v.Results)
}

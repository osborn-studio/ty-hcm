// 原提交人及其授权必须在审批、办理和续办时仍有效。
package directory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0029MakerChange 手续中的双方仍有权也不能替换已提交的经办。
func TestPER0029MakerChange(t *testing.T) {
	for _, kind := range []string{"MERGE", "SPLIT"} {
		k := approvedPair(kind)
		k.Approver.Epoch, k.Archive = 3, approvalArchive{savedPair(kind)}
		require.Equal(t, "READY", k.Review().State)
		k.Maker.Actor = "new-maker"
		require.Equal(t, "BLOCKED", k.Review().State, kind)
		// 同一批准重试时不允许改用新的经办。
		k.Result = "NOT_APPLIED"
		require.Equal(t, "BLOCKED", k.Review().State)
		k.Step = "APPROVING"
		require.Equal(t, "TRANSFER", k.Review().State)
	}
}

// submissionArchive 只读合成的原始提交，不根据现任经办拼接授权。
type submissionArchive struct {
	record ResolutionSubmission // 保留原始依据
}

// ReadSubmission 和实际端口同样只接收单据定位。
func (a submissionArchive) ReadSubmission(per.ApprovalKey) (ResolutionSubmission, error) {
	return a.record, nil
}

// submittedPair 两个方向有独立的原提交修订，工作顺序与当前读取相反。
func submittedPair(kind string) submissionArchive {
	id := int64(7)
	if kind == "SPLIT" {
		id = 8
	}
	key := per.ApprovalKey{Tenant: 1, Book: 3, Revision: id, Kind: kind}
	maker := per.ProfileGrant{Member: 1, Binding: 3, Epoch: 2, Actor: "maker", Action: kind, Authority: "now", Works: []int64{102, 101}}
	return submissionArchive{ResolutionSubmission{Key: key, ID: 6, Grant: maker}}
}

// TestPER0029MakerAuthority 合并与拆回每次都核原经办及委托双方，当次仍有权也不得换绑。
func TestPER0029MakerAuthority(t *testing.T) {
	for _, kind := range []string{"MERGE", "SPLIT"} {
		for _, edit := range approvalEdits() {
			k := approvedPair(kind)
			k.Approver.Epoch, k.Archive = 3, approvalArchive{savedPair(kind)}
			saved := submittedPair(kind)
			delegateApprover(&saved.record.Grant)
			delegateApprover(&k.Maker)
			k.Submission = saved
			require.Equal(t, "READY", k.Review().State)
			// 先办理，再模拟重试刚好换绑、换委托或更换授权依据。
			k.Result = "NOT_APPLIED"
			edit(&k.Maker)
			require.Equal(t, "BLOCKED", k.Review().State)
			k.Step = "APPROVING"
			require.Equal(t, "TRANSFER", k.Review().State)
		}
	}
}

// TestPER0029MakerOrigin 缺原提交或串用其他修订时停办，结果未知仍先查原尝试。
func TestPER0029MakerOrigin(t *testing.T) {
	for _, kind := range []string{"MERGE", "SPLIT"} {
		k := approvedPair(kind)
		k.Approver.Epoch, k.Archive = 3, approvalArchive{savedPair(kind)}
		k.Submission = nil
		require.Equal(t, "BLOCKED", k.Review().State)
		k.Result = "UNKNOWN"
		require.Equal(t, "QUERY", k.Review().State)
		// 未送审的草稿没有冻结来源，在审必须有。
		k.Step = "DRAFT"
		require.Equal(t, "READY", k.Review().State)
		k.Step = "APPROVING"
		require.Equal(t, "TRANSFER", k.Review().State)
		saved := submittedPair(kind)
		saved.record.Key.Revision++
		k.Submission = saved
		require.Equal(t, "TRANSFER", k.Review().State)
	}
}

// TestPER0029MakerReload 续办的当前人未变也必须重新读取原提交，不沿用上次通过。
func TestPER0029MakerReload(t *testing.T) {
	for _, kind := range []string{"MERGE", "SPLIT"} {
		k := approvedPair(kind)
		k.Approver.Epoch, k.Archive = 3, approvalArchive{savedPair(kind)}
		saved := submittedPair(kind)
		k.Submission = &saved
		require.Equal(t, "READY", k.Review().State)
		// 原记录失去可信依据就停办，不能从当前人反推。
		saved.record.Grant.Epoch = 0
		require.Equal(t, "BLOCKED", k.Review().State)
		saved = submittedPair(kind)
		saved.record.ID = 0
		require.Equal(t, "BLOCKED", k.Review().State)
	}
}

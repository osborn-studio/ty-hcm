// 资料更正由原审批步骤采用时仍应复核同名任务实际办理人的资格。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// submitMatchingName26 实际雇用两人后将第一人的姓名更正为第二人同名。
func submitMatchingName26(t *testing.T, x *formal0037) (int64, int64, object) {
	t.Helper()
	target := x.employ0037(t, formalApplicant0037{})
	candidate := x.employ0037(t, formalApplicant0037{Name: "更正核对同名"})
	in := x.identityInputFor26(t, target.PersonID, "NAME", object{"value": "更正核对同名"})
	return target.PersonID, candidate.PersonID, x.reader.call(t, profilePath26+"identity", in, 200)
}

// TestPER0026FormalReviewerLost 只撤销同名核对权，保留审批权并重新预览，旧结论不得沿用。
func TestPER0026FormalReviewerLost(t *testing.T) {
	x := startProfileNameFormal26(t)
	person, candidate, out := submitMatchingName26(t, x)
	before := x.current26(t, person, "NAME")
	checkNameTask26(t, x, candidate, out)
	action := approvalAction(out, "APPROVE")
	old := pendingAction(t, x.checker, action)
	revokeCheckName28(t, x)
	// 重新预览不携带旧凭据，单靠预览过期无法满足这个断言。
	x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	x.checker.call(t, approvalPath+"change", old, 409)
	require.Equal(t, before.ID, x.current26(t, person, "NAME").ID)
}

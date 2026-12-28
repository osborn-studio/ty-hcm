// P52 把审批端未确认提示和 HR 完整当面核对后的实际入职串到同一代录单。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071ProxyWitnessHire 本人未确认仍可审批，只有 HR 完整当面核对后才实际入职。
func TestPER0071ProxyWitnessHire(t *testing.T) {
	x, v, assets := finalProxySaveFlow0036(t)
	v.verifyAllEntries37(t)
	v.readDraft0037(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	page := v.checker.call(t, verifyPath+"read", object{"caseId": sent["caseId"], "purpose": "APPROVAL"}, 200)
	require.Equal(t, "本人未确认", page["confirmation"])
	require.Equal(t, "NO_LOGIN", page["proxyReason"])
	v.approvalPhoto0036(t, sent)
	approved := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	witnessHire71(t, x, v, witnessHireInput71{approved: approved, assets: assets})
}

// witnessHireInput71 同一批准回执与本单已提交的照片版本，不从旧单取凭据。
type witnessHireInput71 struct {
	approved object          // 独立批准
	assets   finalAssets0036 // 当前证卡版本
}

// witnessHire71 证件亲验不等同完整资料核对，先拒绝再凭新见证办理一次。
func witnessHire71(t *testing.T, x *formal0037, v *intake0035, in witnessHireInput71) {
	t.Helper()
	v.refresh0037(t)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: v.d, before: x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: in.approved}
	report, check := a.formalVisit0037(t, v)
	v.reader.call(t, approvalPath+"preview", entryAction(in.approved, "DISPATCH"), 409)
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	v.refresh0037(t)
	v.checkWitness0036(t, x, in.assets)
	require.Equal(t, "WITNESSED", v.selfProxyStatus0035(t).Response)
	a.applyAdded16(t, x.added0037())
	a.checkConfirmation42(t, report, check)
	x.employed0040(t, v.d.ID)
}

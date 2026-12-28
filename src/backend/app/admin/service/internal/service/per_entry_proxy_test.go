// 不论由谁填写，资料和原件标准相同；核卡与现场查验单独核权。
package service

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// proxyFixture 代录持有原办理范围，不用本人入口读取员工账号。
type proxyFixture struct {
	locked  ProxyScope    // 外层命令核准的经办、步骤及原值
	files   EntryPhotos   // 当前原件
	changes []ProxyChange // 交密封端的合成记录
}

// LockProxy 返回已核当前原单，不接受客户端身份。
func (f *proxyFixture) LockProxy(context.Context, *ent.Tx, data.FormTarget) (ProxyScope, error) {
	return f.locked, nil
}

// ProxyFiles 用同一原件边界核对本版材料。
func (f *proxyFixture) ProxyFiles(context.Context, *ent.Tx, data.FormTarget, map[string]string) (EntryPhotos, error) {
	return f.files, nil
}

// RecordProxy 核实后才可留转录原因或代录新值。
func (f *proxyFixture) RecordProxy(_ context.Context, _ *ent.Tx, _ ProxyScope, q ProxyChange) error {
	f.changes = append(f.changes, q)
	return nil
}

// proxySample 代录上下文使用与本人相同的合成证件和工资卡。
func proxySample() (*proxyFixture, ProxyService, ProxyInput) {
	f, _, q := sampleSelf()
	v := verifySample()
	v.Stage, v.Mode = "FILL", "SELF"
	p := &proxyFixture{locked: ProxyScope{Actor: reviewHR(), Facts: f.facts, Review: v, Permitted: f.facts.Form.Allowed}, files: f.files}
	return p, ProxyService{Port: p, Rules: &profileFixture{}}, ProxyInput{Target: q.Target, Action: "TO_PROXY", Request: "proxy"}
}

// TestPER0036ProxyReason 转代录必须有合法原因，不能混入个人资料。
func TestPER0036ProxyReason(t *testing.T) {
	f, s, q := proxySample()
	tx := &ent.Tx{}
	for _, r := range []ProxyReason{{}, {Kind: "OTHER"}, {Kind: "OTHER", Detail: "\n"}, {Kind: "OTHER", Detail: strings.Repeat("字", 501)}, {Kind: "BAD"}} {
		q.Reason = r
		require.Error(t, s.Change(t.Context(), tx, q))
	}
	q.Reason = ProxyReason{Kind: "NO_LOGIN"}
	require.NoError(t, s.Change(t.Context(), tx, q))
	q.Mask, q.Values = []string{"name"}, map[string]string{"name": "改名"}
	require.Error(t, s.Change(t.Context(), tx, q))
	require.Len(t, f.changes, 1)
	require.Equal(t, q.Reason, f.changes[0].Reason)
}

// TestPER0036ProxyFields 代录不免原件、号码和只读校验，不能要求本人真实性勾选。
func TestPER0036ProxyFields(t *testing.T) {
	f, s, q := proxySample()
	tx := &ent.Tx{}
	f.locked.Review.Mode, f.locked.Facts.Form.Mode, q.Action = "PROXY", "PROXY", "PROXY_SUBMIT"
	require.NoError(t, s.Change(t.Context(), tx, q))
	f.files.Card = 0
	require.Error(t, s.Change(t.Context(), tx, q))
	f.files.Card = 3
	q.Mask, q.Values = []string{"bank.number"}, map[string]string{"bank.number": "1234"}
	require.Error(t, s.Change(t.Context(), tx, q))
	// 第二家公司不许代录人修改共用工资卡。
	q.Values["bank.number"] = "00123456789123"
	f.locked.Facts.Plan = perstore.EntryPlan{Stage: "FILL", ReadOnly: true}
	require.Error(t, s.Change(t.Context(), tx, q))
	f.locked.Actor.Card = false
	require.Error(t, s.Change(t.Context(), tx, q))
	require.Len(t, f.changes, 1)
}

// TestPER0036ProxyCorrection 待核验和退回才能直接改代录内容，送审后须先撤回。
func TestPER0036ProxyCorrection(t *testing.T) {
	f, s, q := proxySample()
	q.Action, q.Mask, q.Values = "PROXY_SAVE", []string{"phone"}, map[string]string{"phone": "0012345678912"}
	f.locked.Review.Mode, f.locked.Facts.Form.Mode = "PROXY", "PROXY"
	// 逐步核实可编辑阶段，不能透过审批冻结。
	for _, stage := range []string{"VERIFY", "RETURNED", "APPROVING", "ARRIVAL", "COMPLETED"} {
		f.locked.Facts.Form.Stage, f.locked.Review.Stage, f.locked.Facts.Plan.Stage = stage, stage, stage
		err := s.Change(t.Context(), &ent.Tx{}, q)
		if stage == "VERIFY" || stage == "RETURNED" {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}
	require.Len(t, f.changes, 2)
	require.Equal(t, int64(2), f.changes[0].Review.Version)
}

// TestPER0036NoOverwrite 已核的一项不能被另一条同代结论覆盖。
func TestPER0036NoOverwrite(t *testing.T) {
	v := verifiedSample(t)
	p := reviewProof("phone")
	p.Pass, p.Explanation = false, "重新核对"
	require.Error(t, v.Check(reviewHR(), p))
	require.True(t, v.Results["phone"].Pass)
}

// TestPER0036ArrivalMismatch 现场查验异议并非本人报错，由获权 HR 留核实结果，不能重派继承旧查验。
func TestPER0036ArrivalMismatch(t *testing.T) {
	v := verifiedSample(t)
	v.Stage, v.LoginUnavailable = "ARRIVAL", true
	require.NoError(t, v.Meet(reviewHR(), fullMeeting(v)))
	require.NoError(t, v.FlagArrival(arrivalActor(), "证件对不上"))
	require.False(t, v.MayArrive(arrivalActor()))
	require.Error(t, v.ResolveArrival(arrivalActor(), "核对无误"))
	require.Error(t, v.ResolveArrival(reviewHR(), ""))
	require.NoError(t, v.ResolveArrival(reviewHR(), "已核原件无误"))
	require.True(t, v.MayArrive(arrivalActor()))
	require.Equal(t, "ARRIVAL", v.Stage)
}

// TestPER0036SharedProxy 代录只读资料核实需逐版确认，但不得生成本人认可。
func TestPER0036SharedProxy(t *testing.T) {
	f, s, q := proxySample()
	f.locked.Review.Stage, f.locked.Review.Mode = "SUPPLEMENT", "PROXY"
	f.locked.Facts.Plan = perstore.EntryPlan{Stage: "SUPPLEMENT", ReadOnly: true, Reconfirm: true}
	form := &f.locked.Facts.Form
	form.Stage, form.Mode = "SUPPLEMENT", "PROXY"
	form.Content.Returns = map[string]data.FormReturn{"name": {Reason: 11, Edition: 4, ReadOnly: true}}
	form.Content.Fields = map[string]data.FormValue{"name": {Ref: 42, Edition: 4, Source: "SHARED"}}
	// 代录人只能核实已经出示的版本，没有本人确认。
	q.Action = "PROXY_SUBMIT"
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	q.Checked = map[string]int64{"name": 3}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, q))
	q.Checked["name"] = 4
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, q))
	require.False(t, f.changes[0].Review.Confirmed())
	require.Equal(t, "VERIFY", f.changes[0].Review.Stage)
}

// TestPER0034ProxyNormal 代录原因进入密封前统一规范化，本人模式不得夹带说明。
func TestPER0034ProxyNormal(t *testing.T) {
	r, ok := (ProxyReason{Kind: "OTHER", Detail: " 现场协助 "}).normal("PROXY")
	require.True(t, ok)
	require.Equal(t, "现场协助", r.Detail)
	requireProxyRejects(t)
	r, ok = (ProxyReason{Kind: "NO_LOGIN"}).normal("PROXY")
	require.True(t, ok)
	require.Equal(t, "NO_LOGIN", r.Kind)
}

// requireProxyRejects 缺原因、夹带说明、空白说明或未知模式一律拒绝。
func requireProxyRejects(t *testing.T) {
	t.Helper()
	// 每项异常原因都必须返回失败。
	if _, ok := (ProxyReason{}).normal("PROXY"); ok {
		t.Fatal("代录缺少原因")
	}
	// 预设原因不能另带说明。
	if _, ok := (ProxyReason{Kind: "NO_LOGIN", Detail: "说明"}).normal("PROXY"); ok {
		t.Fatal("预设原因夹带说明")
	}
	// 其他原因不能只有空白。
	if _, ok := (ProxyReason{Kind: "OTHER", Detail: "  "}).normal("PROXY"); ok {
		t.Fatal("其他原因空白")
	}
	// 本人模式不能夹带代录原因。
	if _, ok := (ProxyReason{Kind: "OTHER", Detail: "现场协助"}).normal("SELF"); ok {
		t.Fatal("本人模式夹带代录说明")
	}
	// 未知填写方式一律拒绝。
	if _, ok := (ProxyReason{}).normal("UNKNOWN"); ok {
		t.Fatal("未知填写方式")
	}
}

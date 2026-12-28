// 共用资料装配只认主库锁内的当版表单、现值、补交和本人异议。
package data

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileMaterialCheck 用真实密封表单建立一次锁内资料核对。
func profileMaterialCheck(t *testing.T, f unsealFixture, shared bool) EntryProfileCheck {
	t.Helper()
	person := f.db.HcmPerPerson.Create().SetTenantID(f.doc.TenantID).SetOriginBookID(f.doc.BookID).SetRevisionID(f.doc.RevisionID).
		SetPersonKey(f.doc.SubjectKey).SetPersonNo("profile-material").SetDisplayName("合成员工").SetProofRef("verified").SetState("ACTIVE").SaveX(f.ctx)
	f.doc = f.db.HcmPerDocket.UpdateOne(f.doc).SetPersonID(person.ID).SaveX(f.ctx)
	return EntryProfileCheck{Operator: EntryOperator{Actor: roles.Actor{TenantID: uint32(f.doc.TenantID), BookID: f.doc.BookID}, At: time.Now().UTC()},
		Revision: f.doc.RevisionID, Root: person.ID, Profile: perstore.EntryProfile{Shared: shared}}
}

// TestPER0036ProfileMaterialsRead 普通入职通过共用解封口核现值，不虚构共享状态或差异。
func TestPER0036ProfileMaterialsRead(t *testing.T) {
	f := newUnsealFixture(t)
	k := profileMaterialCheck(t, f, false)
	require.NoError(t, (EntryProfileMaterials{Store: f.repo}).Read(f.ctx, unsealTx(t, f.db), &k))
	require.False(t, k.Profile.WasShared)
	require.Zero(t, k.Profile.Changed)
	require.Zero(t, k.Profile.Missing&perstore.NameValue)
	require.Zero(t, k.Profile.Missing&perstore.PhoneValue)
	require.Zero(t, k.Profile.Missing&perstore.IDValue)
	require.Zero(t, k.Profile.Missing&perstore.CardValue)
	require.NotZero(t, k.Profile.Missing&perstore.IDPhoto)
	require.NotZero(t, k.Profile.Missing&perstore.CardPhoto)
}

// TestPER0036ProfileMaterialsShared 比较上次确认版与现用版，同时还原补交和未决异议。
func TestPER0036ProfileMaterialsShared(t *testing.T) {
	f := newUnsealFixture(t)
	k := profileMaterialCheck(t, f, true)
	f.doc = f.db.HcmPerDocket.UpdateOne(f.doc).SetOwnerEpoch(1).SetFillMode("PROXY").SetWriterRef("binding:7").SaveX(f.ctx)
	f.form.Returns = map[string]FormReturn{"phone": {Reason: 91, Edition: 1}}
	f.db.HcmPerDocket.UpdateOne(f.doc).SetForm(marshalProfileForm(t, f.form)).SaveX(f.ctx)
	f.doc = f.db.HcmPerDocket.GetX(f.ctx, f.doc.ID)
	// 当前仍有另一份工作，姓名现值已经换版。
	f.db.HcmPerEntryAccess.Update().SetDedicated(false).SaveX(f.ctx)
	f.db.HcmPerProfile.Create().SetTenantID(f.doc.TenantID).SetPersonID(k.Root).SetFieldCode("NAME").SetEdition(2).
		SetSecretID(f.form.Fields["name"].Ref).SetRevisionID(f.doc.RevisionID).SetCommandID(11).SetActiveFrom(k.Operator.At.Add(-time.Hour)).SaveX(f.ctx)
	// 真实代录与本人异议均通过生产证据口追加。
	addProfileDispute(t, f)
	record, err := perstore.ProxyStatus(f.ctx, unsealTx(t, f.db), f.doc)
	require.NoError(t, err)
	require.Equal(t, "DISPUTED", record.Response)
	require.NoError(t, (EntryProfileMaterials{Store: f.repo}).Read(f.ctx, unsealTx(t, f.db), &k))
	require.True(t, k.Profile.WasShared)
	require.True(t, k.Profile.Disputed)
	require.Equal(t, perstore.NameValue, k.Profile.Changed)
	require.Equal(t, perstore.PhoneValue, k.Profile.PreviousRequired)
}

// TestPER0036ProfileMaterialsScope 别的修订、企业或人员不能拼接成同一核对依据。
func TestPER0036ProfileMaterialsScope(t *testing.T) {
	f := newUnsealFixture(t)
	k := profileMaterialCheck(t, f, false)
	for _, mutate := range []func(*EntryProfileCheck){
		func(k *EntryProfileCheck) { k.Revision++ },
		func(k *EntryProfileCheck) { k.Root++ },
		func(k *EntryProfileCheck) { k.Operator.Actor.TenantID++ },
	} {
		bad := k
		mutate(&bad)
		require.Error(t, (EntryProfileMaterials{Store: f.repo}).Read(f.ctx, unsealTx(t, f.db), &bad))
	}
}

// TestPER0036ProfileMaterialsDependency 缺密钥或计期依据时不得把读取失败当成缺件继续办理。
func TestPER0036ProfileMaterialsDependency(t *testing.T) {
	f := newUnsealFixture(t)
	k := profileMaterialCheck(t, f, false)
	repo := f.repo
	repo.Uses.Clock = nil
	require.Error(t, (EntryProfileMaterials{Store: repo}).Read(f.ctx, unsealTx(t, f.db), &k))
}

// marshalProfileForm 以生产格式保存仅含受控引用的表单。
func marshalProfileForm(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

// addProfileDispute 依次通过生产证据口追加代录与本人异议。
func addProfileDispute(t *testing.T, f unsealFixture) {
	t.Helper()
	f.doc = f.db.HcmPerDocket.UpdateOne(f.doc).SetStage("VERIFY").SaveX(f.ctx)
	appendProfileProxy(t, f, profileProxyInput{kind: "START", actor: "issuer", binding: 7})
	f.doc = f.db.HcmPerDocket.GetX(f.ctx, f.doc.ID)
	f.db.HcmPersonBinding.UpdateOneID(81).SetPersonKey(f.doc.SubjectKey).SaveX(f.ctx)
	appendProfileProxy(t, f, profileProxyInput{kind: "DISPUTE", actor: f.doc.SubjectKey, binding: 81})
	f.doc = f.db.HcmPerDocket.GetX(f.ctx, f.doc.ID)
}

// profileProxyInput 一次合成证据动作的身份与绑定。
type profileProxyInput struct {
	kind    string // START 或 DISPUTE
	actor   string // 实际签署人
	binding int64  // 当前绑定
}

// appendProfileProxy 命令、参与身份和证据使用同一真实追加口。
func appendProfileProxy(t *testing.T, f unsealFixture, in profileProxyInput) {
	t.Helper()
	now := time.Now().UTC()
	cmd := f.db.HcmCommand.Create().SetTenantID(f.doc.TenantID).SetBookID(f.doc.BookID).SetActorKey(in.actor).
		SetActionCode("PER_PROXY_" + in.kind).SetObjectKey(fmt.Sprintf("case:%d", f.doc.CaseID)).SetRequestKey(in.kind + strings.Repeat("r", 20)).
		SetRequestDigest(strings.Repeat("d", 64)).SetTraceID(in.kind).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(f.doc.RevisionID)).SetCreatedAt(now).SaveX(f.ctx)
	member := uint32(f.doc.OwnerMember)
	if in.actor == f.doc.SubjectKey {
		member = 1
	}
	// 代录与本人答复都只携带受控原因引用。
	event := perstore.ProxyEvent{Command: cmd, Actor: flow.Actor{MemberID: member, BindingID: in.binding, PersonKey: in.actor}, Reason: "NO_LOGIN",
		Action: per.ProxyAction{Kind: in.kind, ReasonRef: 91, Checked: []string{"phone"}}}
	tx, err := f.db.Tx(f.ctx)
	require.NoError(t, err)
	require.NoError(t, event.Append(f.ctx, tx, f.doc))
	require.NoError(t, tx.Commit())
}

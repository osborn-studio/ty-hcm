// 交接事项复核补充矩阵列权限、责任人身份、办结证据与旧版本拒绝的 HTTP 回归。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0038FollowupMatrixColumns 查看按各自职责列核矩阵，店长或审批人被隐藏时拒绝，反向允许对应读格。
func TestPER0038FollowupMatrixColumns(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	x.item38(t)
	// 仅授予门店查看动作，不授予经办动作。
	perDirect(t, x.a.fixture, x.a.account, "storeView")
	perDirect(t, x.a.fixture, x.a.account, "approvalView")
	hidden := per.InitialFieldMatrix()
	hidden["storeView"]["handover"] = "none"
	hidden["approvalView"]["handover"] = "none"
	(matrixRecord12{0, "INDEPENDENT", hidden}).save(t, x.a.approvalEnv)
	x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 403)
	// 经办列关闭但店长列保留读权限时，店长仍可查看。
	open := per.InitialFieldMatrix()
	open["handle"]["handover"] = "none"
	open["storeView"]["handover"] = "read"
	open["approvalView"]["handover"] = "none"
	(matrixRecord12{0, "INDEPENDENT", open}).save(t, x.a.approvalEnv)
	x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 200)
	// 经办列关闭但审批列保留读权限时，审批人仍可查看。
	approver := per.InitialFieldMatrix()
	approver["handle"]["handover"] = "none"
	approver["approvalView"]["handover"] = "read"
	approver["storeView"]["handover"] = "none"
	(matrixRecord12{0, "INDEPENDENT", approver}).save(t, x.a.approvalEnv)
	x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 200)
}

// TestPER0038FollowupCloseEvidence 人工办结和更正后的自动关闭都写入不可改证据。
func TestPER0038FollowupCloseEvidence(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	x.item38(t)
	x.closeItem38(t)
	first := x.findEvidence38(t, x.id, "CLOSE")
	require.Equal(t, "closed-proof", first["proof"])
	require.Equal(t, x.edition, first["edition"])
	requireEvidenceActor38(t, x, first)
	firstRow := first["row"].(*ent.HcmPerEvidence)
	// 更正后的新人工版本自动关闭也必须写证据且不改原证据。
	next := x.correctCurrent38(t, "correction-c1", "proof-c1")
	second := x.findEvidence38(t, fmt.Sprint(next["followupId"]), "CLOSE")
	require.Equal(t, "proof-c1", second["proof"])
	require.Equal(t, next["edition"], second["edition"])
	requireEvidenceActor38(t, x, second)
	ctx := viewer.NewSystemViewerContext(t.Context())
	oldEv := x.a.db.Client.HcmPerEvidence.GetX(ctx, firstRow.ID)
	require.Equal(t, firstRow.Digest, oldEv.Digest)
	require.Equal(t, firstRow.Basis, oldEv.Basis)
	require.Equal(t, true, x.detailItem38(t, x.id)["superseded"])
}

// findEvidence38 按事项和动作查最近一条人工办理证据。
func (x *followupTest38) findEvidence38(t *testing.T, followupID any, action string) map[string]any {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := x.a.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(1), hcmperevidence.ProofKind("MANUAL_CHECK"),
		hcmperevidence.FollowupID(mustID38(t, fmt.Sprint(followupID)))).Order(ent.Desc(hcmperevidence.FieldID)).AllX(ctx)
	require.Len(t, rows, 1)
	for _, row := range rows {
		var basis map[string]any
		require.NoError(t, json.Unmarshal(row.Basis, &basis))
		if fmt.Sprint(basis["action"]) == action {
			basis["row"] = row
			return basis
		}
	}
	t.Fatal("未找到人工办理证据", action)
	return nil
}

// requireEvidenceActor38 证据必须关联原始命令及责任人当时的成员、绑定和自然人。
func requireEvidenceActor38(t *testing.T, x *followupTest38, basis map[string]any) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := basis["row"].(*ent.HcmPerEvidence)
	require.NotNil(t, row.ProofKey)
	require.Equal(t, x.a.docket.OwnerBindingID, row.BindingID)
	require.Equal(t, x.a.docket.OwnerMember, row.MemberID)
	require.Equal(t, x.a.db.Client.HcmPersonBinding.GetX(ctx, row.BindingID).PersonKey, row.ActorKey)
	// 签名取证据原文，数据库可能规范化 JSON 排版。
	raw, err := json.Marshal(map[string]any{"action": basis["action"], "proof": basis["proof"], "edition": basis["edition"]})
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(raw)), row.Digest)
	require.Positive(t, row.CommandID)
	require.Positive(t, row.MemberID)
	require.Positive(t, row.BindingID)
	require.NotEmpty(t, row.ActorKey)
	require.True(t, x.a.db.Client.HcmCommand.Query().Where(hcmcommand.ID(row.CommandID)).ExistX(ctx))
}

// detailItem38 回读指定事项的最新版本。
func (x *followupTest38) detailItem38(t *testing.T, id any) object {
	t.Helper()
	return x.detailItemAs38(t, x.a.reader, id)
}

// detailItemAs38 以指定会话回读事项最新版本。
func (x *followupTest38) detailItemAs38(t *testing.T, f *fixture, id any) object {
	t.Helper()
	detail := x.a.followupAs(t, f, followupCall38{"detail", x.query}, 200)
	for _, raw := range detail["items"].([]any) {
		if item := raw.(object); fmt.Sprint(item["id"]) == fmt.Sprint(id) {
			return item
		}
	}
	t.Fatal("未回读到事项", id)
	return nil
}

// correctCurrent38 按当前回读版本追加一次更正。
func (x *followupTest38) correctCurrent38(t *testing.T, key, proof string) object {
	t.Helper()
	item := x.detailItem38(t, x.id)
	body := x.correctBody38(item, key, proof)
	return x.a.followupAs(t, x.a.reader, followupCall38{"correct", body}, 200)
}

// TestPER0038FollowupSupersededRejected 已被替代的旧行即使使用原更正凭据另键重提也拒绝且不新增命令或事件。
func TestPER0038FollowupSupersededRejected(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	x.item38(t)
	x.closeItem38(t)
	firstBody := x.correctBody38(x.detailItem38(t, x.id), "correction-old", "proof-old")
	x.a.followupAs(t, x.a.reader, followupCall38{"correct", firstBody}, 200)
	old := x.detailItem38(t, x.id)
	cmdBefore, eventBefore := x.commandEventCounts38(t)
	// 旧行最新版本分别携带原凭据和新凭据、新请求号提交。
	x.a.followupAs(t, x.a.reader, followupCall38{"correct", x.correctBody38(old, "correction-old", "proof-old")}, 409)
	x.a.followupAs(t, x.a.reader, followupCall38{"correct", x.correctBody38(old, "correction-new", "proof-new")}, 409)
	note := x.bodyFor38("note", old, "note-old")
	note["noteKey"] = "old-note"
	x.a.followupAs(t, x.a.reader, followupCall38{"note", note}, 409)
	x.a.followupAs(t, x.a.reader, followupCall38{"close", x.bodyFor38("close", old, "old-close")}, 409)
	cmdAfter, eventAfter := x.commandEventCounts38(t)
	require.Equal(t, cmdBefore, cmdAfter)
	require.Equal(t, eventBefore, eventAfter)
	// 原请求号重放仍回原受理结果且不新增命令事件。
	x.a.followupAs(t, x.a.reader, followupCall38{"correct", firstBody}, 200)
	cmdReplay, eventReplay := x.commandEventCounts38(t)
	require.Equal(t, cmdAfter, cmdReplay)
	require.Equal(t, eventBefore, eventReplay)
}

// commandEventCounts38 返回当前企业命令和事件总量。
func (x *followupTest38) commandEventCounts38(t *testing.T) (int, int) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return x.a.db.Client.HcmCommand.Query().Where(hcmcommand.TenantID(1)).CountX(ctx),
		x.a.db.Client.HcmEvent.Query().Where(hcmevent.TenantID(1)).CountX(ctx)
}

// TestPER0038FollowupOwnerVisibility 负责人没有整单查看权时只看到自己的事项，有整单查看权时照旧看到全部。
func TestPER0038FollowupOwnerVisibility(t *testing.T) {
	x := newFollowupTest38(t)
	first := x.item38(t)
	secondID, _, _ := addOwnerFollowup38(t, x)
	readerDetail := x.a.followupAs(t, x.a.reader, followupCall38{"detail", x.query}, 200)
	require.Len(t, readerDetail["items"], 1)
	require.Equal(t, first["id"], readerDetail["items"].([]any)[0].(object)["id"])
	checkerDetail := x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 200)
	require.Len(t, checkerDetail["items"], 1)
	require.Equal(t, fmt.Sprint(secondID), checkerDetail["items"].([]any)[0].(object)["id"])
	// 无整单查看权且非任何事项负责人时拒绝。
	x.a.followupAs(t, x.a.officer, followupCall38{"detail", x.query}, 403)
	// 授整单经办权后照旧看到全部版本。
	perDirect(t, x.a.fixture, x.a.account, "handle")
	all := x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 200)
	require.Len(t, all["items"], 2)
}

// addOwnerFollowup38 为审批人增加一位独立负责人的手工事项与登记证据。
func addOwnerFollowup38(t *testing.T, x *followupTest38) (int64, int64, string) {
	t.Helper()
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	checker := db.User.Query().Where(user.Username(fmt.Sprint(x.a.checker.login["username"]))).OnlyX(ctx)
	member := db.Membership.Query().Where(membership.TenantID(1), membership.UserID(checker.ID), membership.IsPrimary(true)).OnlyX(ctx)
	binding := db.HcmPersonBinding.Query().Where().Order(ent.Asc("id")).FirstX(ctx)
	// 使用审批人当前真实绑定，避免借用原经办人。
	for _, b := range db.HcmPersonBinding.Query().AllX(ctx) {
		if b.UserID == int64(checker.ID) && b.EndedAt == nil {
			binding = b
		}
	}
	command := db.HcmPerEvidence.Query().Where(hcmperevidence.ProofKind("REGISTER")).FirstX(ctx)
	d := x.a.docket
	tag := rand.Text()
	row := db.HcmPerFollowup.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionID(d.RevisionID).
		SetCompanyKey(d.CompanyKey).SetSubjectKey(d.SubjectKey).SetEpisodeKey("owner-" + tag).SetOriginLineKey("origin-" + tag).
		SetKind("CUSTOM").SetItemKey("item-" + tag).SetRouting("MANUAL").SetEdition(1).SetOwnerMember(int64(member.ID)).
		SetProofRef("owner-proof").SetStatus("PENDING").SaveX(ctx)
	db.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetMemberID(int64(member.ID)).
		SetBindingID(binding.ID).SetActorKey(binding.PersonKey).SetCommandID(command.CommandID).SetEventKey("owner-" + tag).
		SetEdition(1).SetFollowupID(row.ID).SetProofKind("REGISTER").SetProofKey("owner-" + tag).
		SetBasis([]byte(`{"owner":true}`)).SetDigest(strings.Repeat("a", 64)).ExecX(ctx)
	return row.ID, binding.ID, binding.PersonKey
}

// TestPER0038FollowupRegistrationOwnerEvidence 正式登记证据记录责任人当时绑定和自然人，不记成到岗操作人。
func TestPER0038FollowupRegistrationOwnerEvidence(t *testing.T) {
	a, _ := workSetup39(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.ProofKind("REGISTER"), hcmperevidence.RevisionID(a.docket.RevisionID)).OnlyX(ctx)
	binding := db.HcmPersonBinding.GetX(ctx, a.docket.OwnerBindingID)
	require.Equal(t, a.docket.OwnerMember, ev.MemberID)
	require.Equal(t, a.docket.OwnerBindingID, ev.BindingID)
	require.Equal(t, binding.PersonKey, ev.ActorKey)
}

// TestPER0039FollowupVersionRequired 转人工核对和结果登记缺少或非法 expectedVersion 返回 400。
func TestPER0039FollowupVersionRequired(t *testing.T) {
	a, item := workDeliveryFixture39(t, true)
	manual := followupManualBody39(a, item)
	delete(manual, "expectedVersion")
	a.followupAs(t, a.reader, followupCall38{"manual", manual}, 400)
	manual["expectedVersion"] = ""
	a.followupAs(t, a.reader, followupCall38{"manual", manual}, 400)
	result := a.resultBody39(item, deliveryResult39{"UNRESOLVED", "", "", "manual-proof"})
	delete(result, "expectedVersion")
	a.followupAs(t, a.reader, followupCall38{"result", result}, 400)
	result["expectedVersion"] = "01"
	a.followupAs(t, a.reader, followupCall38{"result", result}, 400)
}

// TestPER0038FollowupReassignRecorded 经既有接手记录重新指派后现责任人可办理，旧责任人被拒绝且旧行归属不改。
func TestPER0038FollowupReassignRecorded(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	item := x.item38(t)
	oldMember := x.a.docket.OwnerMember
	checkerBinding := markFollowupTakeover38(t, x)
	perDirect(t, x.a.fixture, x.a.account, "handle")
	// 旧责任人失去办理权，新责任人可办结并写自己的证据，旧行仍保留原责任人。
	x.a.followupAs(t, x.a.reader, followupCall38{"close", x.bodyFor38("close", item, "old-close")}, 403)
	closed := x.a.followupAs(t, x.a.checker, followupCall38{"close", x.bodyFor38("close", item, "new-close")}, 200)
	require.Equal(t, "CLOSED", closed["status"])
	row := x.a.db.Client.HcmPerFollowup.GetX(viewer.NewSystemViewerContext(t.Context()), mustID38(t, fmt.Sprint(item["id"])))
	require.Equal(t, oldMember, row.OwnerMember)
	require.Positive(t, checkerBinding)
}

// markFollowupTakeover38 按既有接手入口落库形态记录新责任人和接手参与记录。
func markFollowupTakeover38(t *testing.T, x *followupTest38) int64 {
	t.Helper()
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	checker := db.User.Query().Where(user.Username(fmt.Sprint(x.a.checker.login["username"]))).OnlyX(ctx)
	member := db.Membership.Query().Where(membership.TenantID(1), membership.UserID(checker.ID), membership.IsPrimary(true)).OnlyX(ctx)
	var binding *ent.HcmPersonBinding
	for _, b := range db.HcmPersonBinding.Query().AllX(ctx) {
		if b.UserID == int64(checker.ID) && b.EndedAt == nil {
			binding = b
		}
	}
	require.NotNil(t, binding)
	d := x.a.docket
	db.HcmPerDocket.UpdateOneID(d.ID).SetOwnerMember(int64(member.ID)).SetOwnerBindingID(binding.ID).SetOwnerEpoch(d.OwnerEpoch + 1).ExecX(ctx)
	cmd := db.HcmCommand.Query().Order(ent.Desc(hcmcommand.FieldID)).FirstX(ctx)
	db.HcmPerInvolvement.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRootCaseID(d.RootCaseID).
		SetRevisionID(d.RevisionID).SetRoleCode("TAKEOVER").SetCommandID(cmd.ID).SetMemberID(int64(member.ID)).
		SetBindingID(binding.ID).SetActorKey(binding.PersonKey).SetRoleMemberID(int64(member.ID)).SetRoleBindingID(binding.ID).
		SetRolePersonKey(binding.PersonKey).SetOwnerEpoch(d.OwnerEpoch + 1).SetBasisDigest(strings.Repeat("a", 64)).ExecX(ctx)
	return binding.ID
}

// TestPER0038FollowupRebindRejected 换绑后同一成员的新自然人不能接管旧责任人的事项。
func TestPER0038FollowupRebindRejected(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	item := x.item38(t)
	rebindFollowupOwner38(t, x)
	next := perLoginHTTP(t, x.a.fixture, x.a.reader.login)
	beforeCmd, beforeEvent := x.commandEventCounts38(t)
	body := x.bodyFor38("close", item, "rebind-close")
	x.a.followupAs(t, next, followupCall38{"close", body}, 403)
	afterCmd, afterEvent := x.commandEventCounts38(t)
	require.Equal(t, beforeCmd, afterCmd)
	require.Equal(t, beforeEvent, afterEvent)
}

// rebindFollowupOwner38 结束原责任人绑定并生成同成员新自然人的有效绑定。
func rebindFollowupOwner38(t *testing.T, x *followupTest38) {
	t.Helper()
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := x.a.docket
	member := db.Membership.GetX(ctx, uint32(d.OwnerMember))
	binding := db.HcmPersonBinding.GetX(ctx, d.OwnerBindingID)
	db.HcmPersonBinding.UpdateOneID(binding.ID).SetEndedAt(time.Now().UTC().Add(-time.Second)).ExecX(ctx)
	db.HcmPersonBinding.Create().SetUserID(int64(*member.UserID)).SetPersonKey("rebind-" + rand.Text()[:8]).
		SetBoundAt(time.Now().UTC().Add(-time.Second)).SetEvidenceRef("rebind").ExecX(ctx)
	db.HcmAccountEpoch.UpdateOneID(int64(*member.UserID)).AddVersion(1).ExecX(ctx)
}

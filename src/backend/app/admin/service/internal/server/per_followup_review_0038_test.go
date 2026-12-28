// 交接事项复核补充矩阵列权限、责任人身份、办结证据与旧版本拒绝的 HTTP 回归。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"strings"
	"testing"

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
	x.a.grantFollowup38(t)
	note := x.bodyFor38("note", first, "private-owner-proof")
	note["noteKey"] = "owner-only"
	x.a.followupAs(t, x.a.reader, followupCall38{"note", note}, 200)
	own := x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 200)
	require.Empty(t, own["notes"])
	perDirect(t, x.a.fixture, x.a.account, "handle")
	all := x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 200)
	require.Len(t, all["items"], 2)
	require.Len(t, all["notes"], 1)
}

// addOwnerFollowup38 为审批人增加一位独立负责人的手工事项与登记证据。
func addOwnerFollowup38(t *testing.T, x *followupTest38) (int64, int64, string) {
	t.Helper()
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	checker := db.User.Query().Where(user.Username(fmt.Sprint(x.a.checker.login["username"]))).OnlyX(ctx)
	member := db.Membership.Query().Where(membership.TenantID(1), membership.UserID(checker.ID), membership.IsPrimary(true)).OnlyX(ctx)
	// 仅取审批人自己的当前有效绑定。
	binding := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(checker.ID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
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
		SetBasis([]byte(`{}`)).SetDigest(strings.Repeat("a", 64)).ExecX(ctx)
	return row.ID, binding.ID, binding.PersonKey
}

// TestPER0038FollowupRegistrationOwnerEvidence 正式登记证据记录责任人当时绑定和自然人，不记成到岗操作人。
func TestPER0038FollowupRegistrationOwnerEvidence(t *testing.T) {
	a, _ := workSetup39(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.ProofKind("REGISTER"), hcmperevidence.RevisionID(a.docket.RevisionID)).OnlyX(ctx)
	binding := db.HcmPersonBinding.GetX(ctx, a.docket.OwnerBindingID)
	var basis struct {
		Owner struct {
			Member  int64  // 登记责任成员
			Binding int64  // 登记绑定
			Key     string // 自然人
		} // 冻结责任人
	}
	require.NoError(t, json.Unmarshal(ev.Basis, &basis))
	require.Equal(t, a.docket.OwnerMember, basis.Owner.Member)
	require.Equal(t, a.docket.OwnerBindingID, basis.Owner.Binding)
	require.Equal(t, binding.PersonKey, basis.Owner.Key)
	require.NotEqual(t, binding.ID, ev.BindingID)
	require.Equal(t, "m3", ev.ActorKey)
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

// TestPER0038FollowupReassignRecorded 正式登记后单项改派，只有新责任人可办结，原件归属不变。
func TestPER0038FollowupReassignRecorded(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	item := x.item38(t)
	other, checkerBinding, _ := addOwnerFollowup38(t, x)
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmPerFollowup.GetX(ctx, other).OwnerMember
	body := x.bodyFor38("reassign", item, "change-owner")
	body["ownerMemberId"] = fmt.Sprint(next)
	// 非经办人不可指派，候选人也需有交接办理权。
	x.a.followupAs(t, x.a.checker, followupCall38{"reassign", body}, 403)
	x.a.followupAs(t, x.a.reader, followupCall38{"reassign", body}, 403)
	perDirect(t, x.a.fixture, x.a.account, "handle")
	x.reassignOnce38(t, body)
	x.checkReassigned38(t, item, checkerBinding)
}

// reassignOnce38 原请求回读，过期页面再次提交不能追加记录。
func (x *followupTest38) reassignOnce38(t *testing.T, body object) {
	t.Helper()
	call := followupCall38{"reassign", body}
	out := x.a.followupAs(t, x.a.reader, call, 200)
	require.Equal(t, out, x.a.followupAs(t, x.a.reader, call, 200))
	body["requestId"] = rand.Text()
	x.a.followupAs(t, x.a.reader, call, 409)
	// 核对独立命令、登记依据和实际指派人。
	ev := x.findEvidence38(t, x.id, "REASSIGN")
	require.Equal(t, "change-owner", ev["proof"])
	row := ev["row"].(*ent.HcmPerEvidence)
	require.Equal(t, x.a.docket.OwnerBindingID, row.BindingID)
	ctx := viewer.NewSystemViewerContext(t.Context())
	cmd := x.a.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_FOLLOWUP_REASSIGN")).OnlyX(ctx)
	require.Equal(t, cmd.ID, row.CommandID)
}

// checkReassigned38 重新指派只变当前责任，不覆盖登记责任或原单经办。
func (x *followupTest38) checkReassigned38(t *testing.T, item object, binding int64) {
	t.Helper()
	current := x.detailItem38(t, x.id)
	require.NotEqual(t, item["ownerMemberId"], current["ownerMemberId"])
	x.a.followupAs(t, x.a.reader, followupCall38{"close", x.bodyFor38("close", current, "old-close")}, 403)
	closed := x.a.followupAs(t, x.a.checker, followupCall38{"close", x.bodyFor38("close", current, "new-close")}, 200)
	require.Equal(t, "CLOSED", closed["status"])
	// 原登记成员和原单经办身份始终保留。
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerFollowup.GetX(ctx, mustID38(t, x.id))
	require.Equal(t, x.a.docket.OwnerMember, row.OwnerMember)
	require.Equal(t, x.a.docket.OwnerBindingID, db.HcmPerDocket.GetX(ctx, x.a.docket.ID).OwnerBindingID)
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.FollowupID(row.ID), hcmperevidence.ProofKind("MANUAL_CHECK")).Order(ent.Desc(hcmperevidence.FieldID)).FirstX(ctx)
	require.Equal(t, binding, ev.BindingID)
}

// TestPER0038FollowupRebindRejected 通过编辑器换绑并重新授权，同成员新自然人仍不能接管旧事项。
func TestPER0038FollowupRebindRejected(t *testing.T) {
	x := newFollowupTest38(t)
	item := x.item38(t)
	id := float64(followupUser(t, x.a))
	authorityRebind(t, x.a.approvalEnv, id, "m3")
	perDirect(t, x.a.fixture, id, "handle")
	next := perLoginHTTP(t, x.a.fixture, x.a.reader.login)
	// 能以经办身份查看整单，排除权限不足造成的假阳性。
	x.a.followupAs(t, next, followupCall38{"detail", x.query}, 200)
	beforeCmd, beforeEvent := x.commandEventCounts38(t)
	body := x.bodyFor38("close", item, "rebind-close")
	x.a.followupAs(t, next, followupCall38{"close", body}, 403)
	afterCmd, afterEvent := x.commandEventCounts38(t)
	require.Equal(t, beforeCmd, afterCmd)
	require.Equal(t, beforeEvent, afterEvent)
	x.checkRebindAssignment38(t, next, item)
}

// checkRebindAssignment38 新绑定不可自行认领旧项，其他有权经办明确指派后才可办理。
func (x *followupTest38) checkRebindAssignment38(t *testing.T, next *fixture, item object) {
	t.Helper()
	body := x.bodyFor38("reassign", item, "rebind-reviewed")
	body["ownerMemberId"] = item["ownerMemberId"]
	call := followupCall38{"reassign", body}
	x.a.followupAs(t, next, call, 403)
	// 经办重新核定同一成员的新绑定，原页面随之失效。
	perDirect(t, x.a.fixture, x.a.account, "handle")
	x.a.followupAs(t, x.a.checker, call, 200)
	x.a.followupAs(t, next, followupCall38{"close", x.bodyFor38("close", item, "old-version")}, 409)
	current := x.detailItemAs38(t, next, x.id)
	closed := x.a.followupAs(t, next, followupCall38{"close", x.bodyFor38("close", current, "new-binding")}, 200)
	require.Equal(t, "CLOSED", closed["status"])
}

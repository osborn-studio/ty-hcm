// 代录原件与接手责任分开核对，两个场景均由接手命令换代。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0036ProxyTransfer 本人提出异议后，接手人必须接续处理，不能直接送审或抹掉异议。
func TestPER0036ProxyTransfer(t *testing.T) {
	a := takeoverFixture(t)
	a.proxyVault0036(t)
	self := a.beforeProxy0036(t)
	a.proxy0036(t, self, "DISPUTE")
	a.revokeEntry0016(t)
	perDirect(t, a.fixture, a.account, "proxyFill")
	approvalConfirm(t, a.officer, a.in)
	// 实际提出人仍可查到异议，新经办复核后须再由本人确认。
	actor := proxyActor0036(t, a.checker)
	status := a.status0036(t, actor)
	if status.CanSubmit() || status.Response != "DISPUTED" || status.Clerk != "m2" {
		t.Fatal("异议或当前责任丢失")
	}
	a.resolveProxy0036(t, self, actor)
}

// resolveProxy0036 接手核实不替代本人的最后认可。
func (a *takeoverSample) resolveProxy0036(t *testing.T, self, actor roles.Actor) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	doc := a.db.Client.HcmPerDocket.GetX(ctx, a.docket.ID)
	request := object{"target": verifyTarget0036(doc.Version, doc.FillEpoch, doc.RevisionID, doc.CaseID),
		"requestId": "dispute-resolve-http", "reason": "两项均已核实无误"}
	a.checker.call(t, verifyPath+"dispute/resolve", request, 200)
	if a.status0036(t, actor).CanSubmit() {
		t.Fatal("异议未经本人重认即生效")
	}
	a.proxy0036(t, self, "CONFIRM")
	if !a.status0036(t, actor).Ready() {
		t.Fatal("本人重认未采用")
	}
}

// proxyVault0036 只在隔离企业安装合成资料密钥。
func (a *takeoverSample) proxyVault0036(t *testing.T) {
	t.Helper()
	// 本夹具只补隔离资料依赖，代录和异议仍全部经正式入口完成。
	vault := &originals21{approvalEnv: a.approvalEnv}
	keys := keysFormal0037(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "PROFILE", "OFFER")
	vault.store = data.SecretRepo{DB: a.db.Client, Keys: keys.Tenant(1), Jobs: server.PersonnelMaterials().Jobs}
	vault.store.Uses = data.UseGuard{Clock: vault, Scopes: vault.scopes}
	a.platform.Materials = func(int64) data.SecretRepo { return vault.store }
}

// beforeProxy0036 使用原经办真实绑定写代录，随后由本人账号表达意见。
func (a *takeoverSample) beforeProxy0036(t *testing.T) roles.Actor {
	t.Helper()
	// 正式核验和当面核对都按当前资料版授权，夹具补一份该公司现行矩阵。
	seedMatrix12(t, a.approvalEnv, "co1")
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	d := db.HcmPerDocket.UpdateOne(a.docket).SetFillMode("PROXY").SetWriterRef(fmt.Sprint(a.docket.OwnerBindingID)).
		SetEffectiveOn(time.Now().UTC()).SetForm([]byte(`{"offer":"1"}`)).AddVersion(1).SaveX(ctx)
	who := issueInput(t, a.approvalEnv, a.before)
	who.subject = d.SubjectKey
	// 本人开户与核对独立，不以代录人代本人签字。
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, who.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		who.record14(ctx, tx)
		return nil
	}).Err)
	a.proxy0036(t, who.actor, "START")
	return self0035(t, a.approvalEnv, d).Actor
}

// proxyActor0036 只接受选中当前账套的实际登录主体。
func proxyActor0036(t *testing.T, f *fixture) roles.Actor {
	t.Helper()
	a := configActor11(t, f).User
	return roles.Actor{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, Choice: a.Choice}
}

// status0036 在当前原单的版本锁内回查代录状态，保留第一份代录签名。
func (a *takeoverSample) status0036(t *testing.T, actor roles.Actor) per.ProxyRecord {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	d := db.HcmPerDocket.GetX(ctx, a.docket.ID)
	q := data.DocketPage{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, OwnerEpoch: d.OwnerEpoch, FillEpoch: d.FillEpoch}
	var v per.ProxyRecord
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		row, err := q.Lock(ctx, tx, actor)
		if err != nil {
			return err
		}
		v, err = perstore.ProxyStatus(ctx, tx, row)
		return err
	}).Err)
	// 指派后不能把历史签字改写为接手人。
	first := db.HcmPerEvidence.Query().Where(e.EventKey("ENTRY_PROXY"), e.Edition(1)).OnlyX(ctx)
	if first.BindingID != a.before.OwnerBindingID || !v.Current(d.OwnerEpoch, d.FillEpoch, v.Edition) {
		t.Fatal("接手覆盖旧代录或版本未换")
	}
	return v
}

// TestPER0036ProxyArrival 待到岗只能移交核实责任，不能继承原确认或覆盖原填写人。
func TestPER0036ProxyArrival(t *testing.T) {
	a := approvalAt(t, takeoverItems, "4001")
	officer := a.approvalAgent(t, "takeover", "entry")
	reasonVault0016(t, officer)
	onboardFixture(t, a)
	out := executionReady(t, a)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	s := &takeoverSample{approvalEnv: a, officer: officer, docket: seedDocket0016(t, a, r), before: r}
	self := s.beforeProxy0036(t)
	a.proxy0036(t, self, "CONFIRM")
	// 真实批准已完成，进入原批准的报到核验阶段。
	db.HcmPerDocket.UpdateOne(s.docket).SetStage("ARRIVAL").AddVersion(1).ExecX(ctx)
	s.revokeEntry0016(t)
	q := approvalAction(out, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = "原经办失权", db.HcmDirectGrant.Query().Where(g.ItemID("per.takeover")).OnlyX(ctx).MembershipID
	approvalConfirm(t, officer, q)
	s.arrivalProxy0036(t, self)
}

// arrivalProxy0036 现经办核看原确认后仍须本人补作有效确认。
func (s *takeoverSample) arrivalProxy0036(t *testing.T, self roles.Actor) {
	t.Helper()
	actor := proxyActor0036(t, s.officer)
	v := s.status0036(t, actor)
	d := s.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(t.Context()), s.docket.ID)
	if v.Ready() || !v.CanSubmit() || *d.WriterRef != fmt.Sprint(s.before.OwnerBindingID) {
		t.Fatal("接手继承确认或覆盖原填写人")
	}
	s.proxy0036(t, self, "CONFIRM")
	if !s.status0036(t, actor).Ready() {
		t.Fatal("本人重认后仍无法核实")
	}
	// 已批接手后查实有误，仍由接手人留证，不覆盖原代录人。
	s.proxy0036(t, self, "DISPUTE")
	s.proxy0036(t, actor, "REOPEN")
	after := s.status0036(t, actor)
	if after.Clerk != v.Clerk || after.Response != "REOPEN" || after.Ready() {
		t.Fatal("接手核实未阻断到岗或覆盖了历史代录人")
	}
}

// proxyReason0036 异议及核实各自绑定当次独立的密封说明。
func proxyReason0036(ctx context.Context, tx *ent.Tx, q *perstore.ProxyEvent) error {
	if q.Action.Kind != "DISPUTE" && q.Action.Kind != "UPHOLD" && q.Action.Kind != "REOPEN" {
		return nil
	}
	k := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	vault, err := per.NewEnvelope(k)
	if err != nil {
		return err
	}
	q.Action.ReasonRef, err = perstore.RecordReason(perstore.WithPersonnelVault(ctx, vault), tx, q.Command, "核验本人提出的旧稿异议")
	return err
}

// appendProxy0036 说明和代录动作在同一笔命令内提交。
func appendProxy0036(ctx context.Context, tx *ent.Tx, event perstore.ProxyEvent, d *ent.HcmPerDocket) error {
	if err := proxyReason0036(ctx, tx, &event); err != nil {
		return err
	}
	return event.Append(ctx, tx, d)
}

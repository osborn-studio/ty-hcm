// 无旧来源的本人开户、独立登录、真实分块和逐项核查。
package server_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// activate0037 由经办签发、本人使用，均使用当次原单命令，未替换任何既有凭据。
func (v *intake0035) activate0037(t *testing.T, operator uint32, password string) identity.EntryScope {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	a := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID)).OnlyX(ctx)
	now := time.Now().UTC()
	s := data.Activation{Tenant: 1, User: uint32(a.UserID), Operator: operator, Command: v.command(t, "PER_ISSUE_TICKET").ID,
		Epoch: a.Epoch, Subject: v.d.SubjectKey, At: now, Expires: now.Add(time.Hour), Proof: "face"}
	var ticket data.ActivationTicket
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		var err error
		ticket, err = data.IssueActivation(ctx, tx, s)
		return err
	}).Err)
	// 通过首次启用后的专用会话获得实际填写权限。
	s.Operator, s.Command = s.User, v.command(t, "PER_ACTIVATE").ID
	use := data.ActivationUse{Verified: s, Ticket: ticket}
	return v.login0037(t, use, password)
}

// login0037 登录身份取平台签发结果，不能从待填写的原单构造本人授权。
func (v *intake0035) login0037(t *testing.T, use data.ActivationUse, password string) identity.EntryScope {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	auth := identity.New(db, v.key)
	hash, err := auth.OnboardPassword(password)
	ensure(t, err)
	use.PasswordHash = hash
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error { return data.ConsumeActivation(ctx, tx, use) }).Err)
	return v.loginKnown0037(t, use.Verified.User, password)
}

// save0037 锁内按本人表单实际可写项密封，姓名与证件号写入正式用途。
func (v *intake0035) save0037(t *testing.T, s identity.EntryScope, a formalApplicant0037) data.EntryMaterials {
	t.Helper()
	ctx := v.ctx
	v.store.Session = roles.Actor{TenantID: s.Tenant, UserID: s.User, MembershipID: s.Member, BookID: s.Book, Epoch: s.Epoch}
	if a.Existing != 0 {
		return v.reuse0037(t, s)
	}
	d := v.d
	w := data.SelfWrite{Session: s, Target: data.FormTarget{Case: s.Case, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}, Store: v.store}
	m := data.EntryMaterials{Store: v.store, Write: w, Command: v.command(t, "PER_SELF_SAVE").ID}
	err := roles.AttemptTransaction(ctx, v.db.Client, func(tx *ent.Tx) error { return m.Save(ctx, tx, a.details0037()) }).Err
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.GetX(ctx, d.ID)
	m.Write.Target.Version = v.d.Version
	return m
}

// photo0037 本人按用途逐件声明、分块并合件，送审不依赖旧 file 记录。
func (v *intake0035) photo0037(t *testing.T, m *data.EntryMaterials, kind string) []byte {
	t.Helper()
	b := draftImage(t)
	m.Command = v.command(t, "PER_ASSET").ID
	s := m.Write.Session
	p := data.UploadPlan{Tenant: int64(s.Tenant), Book: s.Book, Case: s.Case, Member: int64(s.Member), Binding: s.Binding, Actor: v.d.SubjectKey, Command: m.Command,
		Target: m.UploadTarget(), Category: kind, Sequence: 1, Edition: 1, Extension: "png", Size: int64(len(b)), Digest: fmt.Sprintf("%x", sha256.Sum256(b))}
	t.Log("开始上传", kind)
	u := m.Upload()
	_, err := u.Begin(v.ctx, p)
	ensure(t, err)
	v.uploadParts0037(t, u, p, b)
	// 已上传的全部块须核过同一版声明。
	_, err = m.Attach(v.ctx, p, kind)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.GetX(v.ctx, v.d.ID)
	m.Write.Target.Version = v.d.Version
	if kind == "ID_BOTH" {
		v.body = b
	}
	return b
}

// uploadParts0037 分块摘要逐块计算，不能把整件作为超长单块传送。
func (v *intake0035) uploadParts0037(t *testing.T, u data.UploadRepo, p data.UploadPlan, raw []byte) {
	t.Helper()
	for i := int32(1); len(raw) > 0; i++ {
		part := raw[:min(len(raw), perstore.ChunkSize)]
		_, err := u.Receive(v.ctx, data.UploadPart{Plan: p, Ordinal: i, Digest: fmt.Sprintf("%x", sha256.Sum256(part)), Size: int64(len(part)), Content: bytes.NewReader(part)})
		ensure(t, err)
		raw = raw[len(part):]
	}
}

// sign0037 专用凭据提交时登记本人的本次声明，证据与原单切步在同一事务。
func (v *intake0035) sign0037(t *testing.T, m data.EntryMaterials) {
	t.Helper()
	ctx, w, d := v.ctx, m.Write, v.d
	w.Store = m.Store
	cmd := v.command(t, "PER_ENTRY_SUBMIT")
	err := roles.AttemptTransaction(ctx, v.db.Client, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, m.Store.Session, roles.AccountOperation{}); err != nil {
			return err
		}
		return v.declare0037(tx, w, cmd.ID)
	}).Err
	ensure(t, err)
	// 提交后回读原单，声明必须已把阶段切到核验。
	v.d = v.db.Client.HcmPerDocket.GetX(ctx, d.ID)
	if v.d.Stage != "VERIFY" {
		t.Fatal("声明后尚未进入核验")
	}
}

// declare0037 写入本次勾选的真人、修订和声明依据，不能拿他人声明充数。
func (v *intake0035) declare0037(tx *ent.Tx, w data.SelfWrite, cmd int64) error {
	ctx, d := v.ctx, v.d
	w.At, w.Submit, w.Digest, w.Command = time.Now().UTC(), true, d.BasisDigest, cmd
	proof, err := tx.HcmPerEvidence.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetCommandID(cmd).
		SetMemberID(int64(w.Session.Member)).SetBindingID(w.Session.Binding).SetActorKey(d.SubjectKey).SetEventKey("ENTRY_TRUTH").SetEdition(d.Version).
		SetBasis([]byte(`{"truth":true}`)).SetDigest(d.BasisDigest).Save(ctx)
	if err != nil {
		return err
	}
	w.Truth = proof.ID
	return data.SaveEntryForm(ctx, tx, w)
}

// fill0037 不修改原单阶段、本人绑定和密封资料的既有版本。
func (x *formal0037) fill0037(t *testing.T, d *ent.HcmPerDocket) *intake0035 {
	t.Helper()
	v, m := x.beginFill0037(t, d)
	confirmed := m.Write.Confirm
	m.Write.Confirm = nil
	v.photo0037(t, &m, "ID_BOTH")
	v.photo0037(t, &m, "BANK_CARD")
	t.Log("完成原件归单")
	// 逐项重认只随最终声明提交，上传本身不能代替本人确认。
	m.Write.Confirm = confirmed
	v.sign0037(t, m)
	v.readDraft0037(t)
	return v
}

// readDraft0037 取实际提交的受控引用作为核验依据。
func (v *intake0035) readDraft0037(t *testing.T) {
	t.Helper()
	var c data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &c))
	v.file = c.Originals.Files[0]
	r := v.db.Client.HcmRevision.GetX(v.ctx, v.d.RevisionID)
	v.draft = object{"caseId": fmt.Sprint(v.d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "version": fmt.Sprint(r.Version)}
}

// approve0037 旧来源关闭后，七项核实、展示原件和批准缺一不可。
func (x *formal0037) approve0037(t *testing.T, d *ent.HcmPerDocket) (*intake0035, object) {
	t.Helper()
	v := x.fill0037(t, d)
	t.Log("本人已激活、密封、上传和签署")
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	t.Log("七项核验完成")
	x.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	return v, approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
}

// beginFill0037 共用本人激活和资料密封，后续可按本单真实槽位分别上传。
func (x *formal0037) beginFill0037(t *testing.T, d *ent.HcmPerDocket) (*intake0035, data.EntryMaterials) {
	t.Helper()
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	v := &intake0035{originals21: o, ctx: x.ctx}
	v.platform.Materials = func(int64) data.SecretRepo { return v.store }
	s := x.session0037(t, v)
	t.Log("本人独立登录")
	m := v.save0037(t, s, x.person)
	t.Log("资料密封")
	return v, m
}

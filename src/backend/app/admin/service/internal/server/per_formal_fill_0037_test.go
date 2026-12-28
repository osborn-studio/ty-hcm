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

// fill0037 本人经专用入口完成读取、暂存、上传和声明，不修改原单阶段和密封版本。
func (x *formal0037) fill0037(t *testing.T, d *ent.HcmPerDocket) *intake0035 {
	t.Helper()
	v, f := x.selfOpen0035(t, d)
	t.Log("本人独立登录")
	view := v.selfRead0037(t, f)
	x.selfBegin0037(t, v, f, view)
	t.Log("资料密封")
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	t.Log("完成原件归单")
	// 声明前再读当前页，补交与重认项随声明一并提交。
	view = v.selfRead0037(t, f)
	v.selfDeclare0037(t, f, view)
	t.Log("本人声明送审")
	v.readDraft0037(t)
	return v
}

// selfBegin0037 首次填写提交资料，已有在职共用资料时只确认只读拒绝改写。
func (x *formal0037) selfBegin0037(t *testing.T, v *intake0035, f *fixture, view object) {
	t.Helper()
	if x.person.Existing != 0 {
		// 共用资料只读，借暂存改写他人现版必须被拒绝。
		values := x.person.details0037()
		checkSharedFields0037(t, view, values)
		values["name"] = "借用改写姓名"
		f.call(t, "my-entry/save", v.selfBody0037(t, values), 409)
		return
	}
	v.selfSave0037(t, f, x.person.details0037())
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

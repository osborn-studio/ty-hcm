// P42、P43 资料仓储通过真实密封版本核对命令、变更原因、查重标记与在用版本。
package localdb

import (
	"bytes"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"log"
	"testing"
	"time"
)

// correction26 同一企业的实库档案及两家在职公司。
type correction26 struct {
	entryGuard                          // 原企业和账号
	m          service.ProfileMaterials // 真实密封入口
	a          data.ProfileAdoption     // 资料现值和本次范围
}

// newCorrection26 为员工建立两份完整工作，申请仅持当前版本的密封引用。
func newCorrection26(t *testing.T, field string) correction26 {
	t.Helper()
	f := guardedEntry(t)
	rev := f.revision(t, "company", "identity")
	p := f.person(rev)
	uses := f.works(t, p)
	s := f.store25(t, f.actor())
	a := data.ProfileAdoption{Keys: s.Keys, Tenant: p.TenantID, Person: p.ID, Field: field, Command: f.command("profile", "operator"), At: f.draft.Registration.At, Uses: uses}
	if field != "PHONE" {
		a.Revision = &rev
	}
	u := data.SecretUse{Tenant: a.Tenant, Person: a.Person, Command: a.Command, Book: uses[0].Book, Company: uses[0].Company, Subject: p.PersonKey, Scope: "profile/change"}
	return correction26{entryGuard: f, m: service.ProfileMaterials{Store: s, Use: u}, a: a}
}

// save26 在本次命令事务内只密封新值，不更改员工在用资料。
func (f *correction26) save26(in service.Correction) (service.ProfileRefs, error) {
	var refs service.ProfileRefs
	err := f.write(func(tx *ent.Tx) error {
		var err error
		refs, err = f.m.SealChange(f.ctx, tx, in)
		return err
	})
	if err == nil {
		f.a.Secret = refs.Value.ID
	}
	return refs, err
}

// install26 验证资料仓储采用时按真实工作登记，独立审批的通过条件由原审批流程验证。
func (f correction26) install26(t *testing.T) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		if _, err := f.a.VerifyUses(f.ctx, tx, f.m.Use.Subject); err != nil {
			return err
		}
		_, err := data.AdoptProfile(f.ctx, tx, f.a)
		return err
	}))
}

// current26 查询同一人员、同一字段唯一仍在使用的版本。
func (f correction26) current26() *ent.HcmPerProfile {
	return f.db.Client.HcmPerProfile.Query().Where(v.PersonID(f.a.Person), v.FieldCode(f.a.Field), v.ActiveUntilIsNil()).OnlyX(f.ctx)
}

// TestPER0026SealedPhone 两家公司即时共用一个新版本，号码和事由分别密封，办理记录不带原文。
func TestPER0026SealedPhone(t *testing.T) {
	f := newCorrection26(t, "PHONE")
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(prev)
	in := service.Correction{Field: "PHONE", Region: "86", Value: "13800004242", Reason: "合成电话回访确认"}
	refs, err := f.save26(in)
	require.NoError(t, err)
	f.install26(t)
	// 外部事务按现值号、原命令和两份合法工作用途回查。
	current := f.current26()
	require.Equal(t, refs.Value.ID, *current.SecretID)
	require.Equal(t, f.a.Command, current.CommandID)
	require.Equal(t, 2, f.db.Client.HcmPerRetention.Query().Where(u.ProfileID(current.ID)).CountX(f.ctx))
	f.checkLog26(t, refs, in, logs.String())
	verifyEntryGuard(t, f.db)
}

// checkLog26 说明、号码和修订可按命令追溯，序列化的日志及写入元数据不含原文。
func (f correction26) checkLog26(t *testing.T, refs service.ProfileRefs, in service.Correction, logs string) {
	t.Helper()
	c := f.db.Client
	phone, why := c.HcmPerSecret.GetX(f.ctx, refs.Value.ID), c.HcmPerSecret.GetX(f.ctx, refs.Reason.ID)
	require.NotEqual(t, phone.ID, why.ID)
	require.Equal(t, "REASON", why.Item)
	require.Equal(t, f.a.Command, *why.CommandID)
	require.Equal(t, f.a.Command, *phone.CommandID)
	cmd := c.HcmCommand.GetX(f.ctx, f.a.Command)
	require.Equal(t, "operator", cmd.ActorKey)
	// 只检查命令元数据和捕获日志，失败时不输出密文。
	if bytes.Contains([]byte(logs+cmd.String()), []byte(in.Value)) || bytes.Contains([]byte(logs+cmd.String()), []byte(in.Reason)) {
		t.Fatal("变更日志或命令含手机号或事由原文")
	}
}

// TestPER0026NewMarker 提议换证后仍见旧版，采用时才切换，两次采用有各自独立修订。
func TestPER0026NewMarker(t *testing.T) {
	f := newCorrection26(t, "ID")
	in := service.Correction{Field: "ID", Kind: "PASSPORT", Value: "A0004242", Reason: "合成历史证件"}
	_, err := f.save26(in)
	require.NoError(t, err)
	f.install26(t)
	old := f.current26()
	f.next26(old, f.revision(t, "company", "identity"))
	in.Value, in.Reason = "B0004343", "合成换证"
	// 只提交新件时不能把提议值当成正式资料。
	refs, err := f.save26(in)
	require.NoError(t, err)
	require.Equal(t, old.ID, f.current26().ID)
	f.install26(t)
	require.Equal(t, refs.Value.ID, *f.current26().SecretID)
	require.NotNil(t, f.db.Client.HcmPerProfile.GetX(f.ctx, old.ID).ActiveUntil)
	f.match26(t, in)
	verifyEntryGuard(t, f.db)
}

// next26 同一个人的下一笔独立修订与命令。
func (f *correction26) next26(old *ent.HcmPerProfile, revision int64) {
	f.a.Revision = &revision
	f.a.At = f.a.At.Add(time.Second)
	f.a.Previous, f.a.Expected = old.ID, old.Version
	f.a.Command = f.command("profile", "operator")
	f.m.Use.Command = f.a.Command
}

// match26 故意使用不同姓名，按已采用证件的独立匹配标记检索现根。
func (f correction26) match26(t *testing.T, in service.Correction) {
	t.Helper()
	raw := []byte(in.Value)
	marker, err := f.m.Store.Keys.DocumentMarker(in.Kind, raw)
	clear(raw)
	require.NoError(t, err)
	q := data.CandidateQuery{Tenant: f.a.Tenant, Document: in.Kind, Name: "另一姓名", Marker: marker}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		hits, err := data.LockCandidates(f.ctx, tx, q)
		require.NoError(t, err)
		require.Len(t, hits, 1)
		require.True(t, hits[0].Strong)
		require.Equal(t, f.a.Person, hits[0].Root)
		return nil
	}))
}

// TestPER0026Occupied 已属于另一档案的证件不能被申请，拒绝时不增加密文或用途。
func TestPER0026Occupied(t *testing.T) {
	f := newCorrection26(t, "ID")
	in := service.Correction{Field: "ID", Kind: "PASSPORT", Value: "A0004343", Reason: "合成核实"}
	_, err := f.save26(in)
	require.NoError(t, err)
	f.install26(t)
	c := f.db.Client
	before := c.HcmPerSecret.Query().CountX(f.ctx)
	uses := c.HcmPerRetention.Query().CountX(f.ctx)
	// 另一名员工持同一号码提交更正。
	p := c.HcmPerPerson.Create().SetTenantID(f.a.Tenant).SetOriginBookID(f.m.Use.Book).SetRevisionID(f.revision(t, "company", "identity")).
		SetPersonKey("other").SetPersonNo("other").SetDisplayName("另一人").SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
	f.m.Use.Person, f.m.Use.Subject, f.m.Use.Command = p.ID, p.PersonKey, f.command("profile", "operator")
	_, err = f.save26(in)
	require.ErrorIs(t, err, roles.ErrConflict)
	require.Equal(t, before, c.HcmPerSecret.Query().CountX(f.ctx))
	require.Equal(t, uses, c.HcmPerRetention.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// TestPER0026OwnerChanged 更正受理后才发生原证件归属冲突，采用前仍须停止。
func TestPER0026OwnerChanged(t *testing.T) {
	f := newCorrection26(t, "ID")
	in := service.Correction{Field: "ID", Kind: "PASSPORT", Value: "A0004399", Reason: "合成核实"}
	_, err := f.save26(in)
	require.NoError(t, err)
	check := func(tx *ent.Tx) error { return f.a.RequireDocumentOwner(f.ctx, tx) }
	require.NoError(t, f.write(check))
	// 归属来自另一份历史迁入的密封档案，前次校验不能复用。
	c := f.db.Client
	p := c.HcmPerPerson.Create().SetTenantID(f.a.Tenant).SetOriginBookID(f.m.Use.Book).SetRevisionID(f.revision(t, "company", "identity")).
		SetPersonKey("other").SetPersonNo("other").SetDisplayName("另一人").SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
	u := f.m.Use
	u.Person, u.Subject, u.Command = p.ID, p.PersonKey, f.command("profile", "operator")
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		_, err := f.m.Store.Write(f.ctx, tx, data.SecretWrite{Use: u, Item: "ID", Kind: in.Kind, Plain: []byte(in.Value)})
		return err
	}))
	// P43 迁入的旧证件必须有核准归属，未采用的孤立密文不能阻断换证。
	f.verifiedOwner26(t, p, in)
	require.ErrorIs(t, f.write(check), roles.ErrConflict)
	require.Zero(t, c.HcmPerProfile.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

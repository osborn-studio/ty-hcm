// 本人填报和原件上传共用原命令、核准填写人及当前用途。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// EntryMaterials 使用本人入口服务端核定的账号、办理版本和命令，拒绝直接传密文编号。
type EntryMaterials struct {
	Store   SecretRepo // 0019 企业密封工具
	Write   SelfWrite  // 0025 本人会话和填写稿
	Command int64      // 当前原单命令
}

// materialForm 在受限入口重新核准的原单和版本。
type materialForm struct {
	EntryForm
	row   *ent.HcmPerDocket // 锁内读取的同一份版本
	actor string            // 从绑定还原的本人身份
}

// docket 发现归属只取当前版，不在这里授予读写资格。
func (m EntryMaterials) docket(ctx context.Context, db *ent.Client) (*ent.HcmPerDocket, error) {
	s, t := m.Write.Session, m.Write.Target
	row, err := db.HcmPerDocket.Query().Where(d.TenantID(int64(s.Tenant)), d.BookID(s.Book), d.CaseID(s.Case), d.RevisionID(t.Revision), d.Version(t.Version), d.FillEpoch(t.Epoch), d.Kind("ENTRY")).Only(ctx)
	return row, entryMoved(err)
}

// load 已持公共锁，逐次以当前时刻核实会话、绑定和填写权。
func (m EntryMaterials) load(ctx context.Context, tx *ent.Tx) (*materialForm, error) {
	a, s := m.Store.Session, m.Write.Session
	if tx == nil || m.Store.Keys == nil || s.Tenant != a.TenantID || s.Book != a.BookID || s.User != a.UserID || s.Member != a.MembershipID {
		return nil, roles.ErrForbidden
	}
	now := time.Now().UTC()
	f, err := LoadEntryForm(ctx, tx, s, now)
	// 只有确实换了版本才算冲突，读库失败不能说成已被别人处理。
	if err != nil {
		return nil, entryMoved(err)
	}
	if !f.Writable || f.Target != m.Write.Target {
		return nil, roles.ErrConflict
	}
	b, err := tx.HcmPersonBinding.Get(ctx, s.Binding)
	if err != nil || b.UserID != int64(s.User) || b.EndedAt != nil || b.BoundAt.After(now) {
		return nil, roles.ErrForbidden
	}
	// 账号本人、命令作者及当前业务单必须一致。
	return m.materialAuthor(ctx, tx, f, b.PersonKey)
}

// materialAuthor 已通过本人入口的账号也不能借用他人的命令。
func (m EntryMaterials) materialAuthor(ctx context.Context, tx *ent.Tx, f EntryForm, person string) (*materialForm, error) {
	row, err := m.docket(ctx, tx.Client())
	if err != nil {
		return nil, err
	}
	cmd, err := tx.HcmCommand.Get(ctx, m.Command)
	if err != nil || cmd.TenantID != row.TenantID || !viewID(cmd.BookID, row.BookID) || row.SubjectKey != person || cmd.ActorKey != selfCommandActor(m.Write.Session) {
		return nil, roles.ErrForbidden
	}
	return &materialForm{f, row, person}, nil
}

// entryUse 同一命令不同资料各有独立用途键。
func entryUse(row *ent.HcmPerDocket, cmd int64, field string) SecretUse {
	return SecretUse{Tenant: row.TenantID, Book: row.BookID, Case: row.CaseID, Command: cmd, Company: row.CompanyKey, Subject: row.SubjectKey, Scope: fmt.Sprintf("entry/%d/%s", row.RevisionID, field)}
}

// Save 在本人保存的原命令内使用真实密封，不接受外部引用或复用已失效版本。
func (m EntryMaterials) Save(ctx context.Context, tx *ent.Tx, values map[string]string) error {
	s := m.Write.Session
	if tx == nil || len(m.Write.Values) != 0 {
		return roles.ErrInvalid
	}
	k := materialTarget{tenant: int64(s.Tenant), book: s.Book, user: int64(s.User), binding: s.Binding, root: s.Case}
	if err := m.Store.lockRequest(ctx, tx, k); err != nil {
		return err
	}
	f, err := m.load(ctx, tx)
	if err != nil {
		return err
	}
	// 在本次提交之前不把任何密文定位交给外部。
	m.Write.Values = make(map[string]int64)
	if err = m.sealValues(ctx, tx, f, values); err != nil {
		return err
	}
	return m.persist(ctx, tx, f)
}

// persist 保存原件和识别依据只取新资料引用的摘要，避免将原文哈希写入原单。
func (m EntryMaterials) persist(ctx context.Context, tx *ent.Tx, f *materialForm) error {
	w, err := m.updated(f)
	if err != nil {
		return err
	}
	return w.saveForm(ctx, tx, f.EntryForm)
}

// updated 归单、暂存和带变更的签署均使用本次密封后的依据。
func (m EntryMaterials) updated(f *materialForm) (SelfWrite, error) {
	w := m.Write
	w.Command, w.Store = m.Command, m.Store
	f.Content.Revision = f.Target.Revision
	raw, err := json.Marshal([]any{f.row.BasisDigest, m.Command, w.Values, f.Content.Originals, f.Content.Card, f.Content.Comparisons})
	if err != nil {
		return SelfWrite{}, err
	}
	w.Digest, w.At = sumText(raw), time.Now().UTC()
	return w, nil
}

// link 每次录入值或拍照变更提升对应项，旧识别作业不能换到新件。
func (c *FormContent) link(field per.PhotoField, v Comparison) {
	if c.Comparisons == nil {
		c.Comparisons = make(map[per.PhotoField]Comparison)
	}
	v.Generation = c.Comparisons[field].Generation + 1
	c.Comparisons[field] = v
}

// CommandActor 账号、成员、绑定与代次都从有效入口派生，本人办理没有代理人。
func (e SelfEntry) CommandActor() string { return selfCommandActor(e.Scope()) }

// selfCommandActor 密封和归单复验使用与命令登记完全相同的身份。
func selfCommandActor(s identity.EntryScope) string {
	return fmt.Sprintf("u:%d:m:%d:b:%d:e:%d", s.User, s.Member, s.Binding, s.Epoch)
}

// 本人查看不授予核验职责，展示键不能充当核验凭证。
package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// route 上传和查看各自校验，不复用写入权限。
func (r selfUploadRun) route() (*api.MyEntryUploadReply, error) {
	in := r.in
	if in.Phase != "VIEW" && in.Phase != "SHOWN" {
		if !selfUploadInput(in) || in.AssetId != 0 || in.ReadKey != "" {
			return nil, roles.ErrInvalid
		}
		return r.execute()
	}
	if in.AssetId <= 0 || in.Edition <= 0 || len(in.Content) != 0 || (in.Phase == "SHOWN") != (in.ReadKey != "") {
		return nil, roles.ErrInvalid
	}
	k, err := r.platform.auth.EntrySession(r.ctx, token(r.ctx), in.CaseId, "DOWNLOAD")
	if err != nil {
		return nil, err
	}
	// 原件号只定位本次表单的一件，受控仓储内再验。
	return r.receive(k)
}

// selfOriginal 每次交付重新建立授权，事务之间不复用原单数据。
type selfOriginal struct {
	scope  identity.EntryScope // 当前本人专用会话
	target data.FormTarget     // 本次页面版
}

// receive 已展示回执沿用同一原件、版本和本次查阅键。
func (r selfUploadRun) receive(k identity.EntryScope) (*api.MyEntryUploadReply, error) {
	in := r.in
	a := selfOriginal{k, data.FormTarget{Case: k.Case, Revision: in.Revision, Version: in.Version, Epoch: in.Epoch}}
	store := r.platform.Materials(int64(k.Tenant))
	store.Session = selfActor(k)
	v := ViewService{Store: data.ViewRepo{Store: store, Revision: a.revision, Authorize: a.authorize, Verify: a.check}}
	q := per.ViewRequest{Route: a.locator(), Asset: in.AssetId, Edition: in.Edition}
	// 展示回执不二次交付原文。
	if in.Phase == "SHOWN" {
		if err := v.Displayed(r.ctx, per.ViewTicket{Request: q, ReadKey: in.ReadKey}); err != nil {
			return nil, roles.ErrForbidden
		}
		return &api.MyEntryUploadReply{State: "VIEWED"}, nil
	}
	got, err := v.Receive(r.ctx, q)
	if err != nil {
		return nil, roles.ErrForbidden
	}
	return &api.MyEntryUploadReply{State: "RETURNED", Content: got.Content, Extension: got.Extension, ReadKey: got.Key}, nil
}

// locator 专用入口以本人填写代次和修订定位，不能带入审批步骤。
func (a selfOriginal) locator() per.ViewRoute {
	k := a.scope
	return per.ViewRoute{Tenant: int64(k.Tenant), Book: k.Book, User: int64(k.User), Binding: k.Binding, Case: k.Case, Revision: a.target.Revision, OwnerEpoch: a.target.Epoch, Purpose: "SELF"}
}

// current 锁内只接受本人当前可见表单，不给终态原件。
func (a selfOriginal) current(ctx context.Context, tx *ent.Tx) (data.SelfEntry, error) {
	e, err := data.LoadSelfEntry(ctx, tx, a.scope, time.Now().UTC())
	if err != nil || e.Form.Target != a.target || e.Form.NeedsRetake() {
		return data.SelfEntry{}, roles.ErrForbidden
	}
	switch e.Form.Stage {
	case "CANCELLED", "TERMINATED", "APPLIED", "COMPLETED":
		return data.SelfEntry{}, roles.ErrForbidden
	}
	return e, nil
}

// revision 只允许访问表单中仍引用的这一版原件。
func (a selfOriginal) revision(ctx context.Context, tx *ent.Tx, q per.ViewRequest) (per.OriginalSet, error) {
	e, err := a.current(ctx, tx)
	if err != nil || q.Route != a.locator() {
		return per.OriginalSet{}, roles.ErrForbidden
	}
	return data.VerifyOriginal(e.Row, q.Asset, q.Edition)
}

// authorize 绑定本人访问版本、资料授权和确认时限。
func (a selfOriginal) authorize(ctx context.Context, tx *ent.Tx, r per.ViewRoute, set per.OriginalSet) (per.ViewGrant, error) {
	e, err := a.current(ctx, tx)
	if err != nil || len(set.Files) != 1 {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	v, err := selfPolicy(ctx, tx, e.Row)
	key := per.OriginalField(set.Files[0].Category)
	if err != nil || !v.Matrix.Allows("selfView", key, false) {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	// 授权版本、资料版本或会话代次变更后，旧查阅键作废。
	digest := sha256.Sum256([]byte(fmt.Sprint(a.scope, a.target, v.Company, "/", v.Store, key)))
	g := per.ViewGrant{Route: r, Member: int64(a.scope.Member), Qualification: a.scope.Version, Source: fmt.Sprint(a.scope.Access), Scope: fmt.Sprintf("%x", digest), Allowed: true}
	if e.Access.ExpiresAt != nil {
		g.Until = *e.Access.ExpiresAt
	}
	return g, nil
}

// check 本人取件资格仅用于本人用途。
func (a selfOriginal) check(_ context.Context, _ *ent.Tx, g per.ViewGrant) error {
	if g.Route != a.locator() || g.Member != int64(a.scope.Member) || g.Qualification != a.scope.Version {
		return roles.ErrForbidden
	}
	return nil
}

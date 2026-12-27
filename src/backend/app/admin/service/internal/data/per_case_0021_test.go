// 用 0020 真实上传归单和 0019 密文、用途验证核看，不接真实身份和审批。
package data

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	// 授准记录通过独立连接检查。
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// fixture21 模拟受控身份、冻结修订及候选池。
type fixture21 struct {
	upload UploadRepo       // 受控上传
	ctx    context.Context  // 测试会话
	repo   ViewRepo         // 真实资料库
	grant  per.ViewGrant    // 实时来源
	set    per.OriginalSet  // 受控必看集合
	bodies map[int64][]byte // 合成原件
}

// originals21 对同一单提交两面独立文件。
func originals21(t *testing.T) *fixture21 {
	u, ctx, _ := fixture20(t)
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		t.Fatal(err)
	}
	route := per.ViewRoute{Tenant: 1, Book: 2, User: 7, Binding: 9, Case: 4, Revision: 6, Task: 8, Step: 1, Generation: 1, Pool: 10, OwnerEpoch: 1, Purpose: "APPROVAL"}
	f := &fixture21{upload: u, ctx: ctx, bodies: make(map[int64][]byte)}
	f.grant = per.ViewGrant{Route: route, Member: 3, Source: "direct", Qualification: 1, Scope: strings.Repeat("a", 64), Allowed: true}
	f.repo = ViewRepo{Store: u.Store, Revision: f.revision, Authorize: f.authorize, Pool: permit21}
	f.set.Document = "ID"
	// 原件从 0020 按序占位、密封并挂接。
	f.attach(t, u, "ID_FRONT", "png")
	f.attach(t, u, "ID_BACK", "jpeg")
	return f
}

// permit21 模拟 0015 已锁定同一任务和当前来源，完成双方自然人回避。
func permit21(context.Context, *ent.Tx, per.ViewGrant) error { return nil }

// revision 冻结集合仅用合成定位。
func (f *fixture21) revision(context.Context, *ent.Tx, per.ViewRequest) (per.OriginalSet, error) {
	return f.set, nil
}

// authorize 返回当前完整授权。
func (f *fixture21) authorize(context.Context, *ent.Tx, per.ViewRoute, per.OriginalSet) (per.ViewGrant, error) {
	return f.grant, nil
}

// attach 不同密文、用途和受控槽位。
func (f *fixture21) attach(t *testing.T, u UploadRepo, slot, ext string) {
	raw := image21(t, ext)
	p := f.plan(raw, slot, ext)
	begin20(t, f.ctx, u, p)
	if _, err := u.Receive(f.ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	// 合件绑定本次命令和独立事项。
	a := adopt20()
	a.Use.Command = p.Command
	a.Use.Scope = slot
	saved, err := u.Attach(f.ctx, p, a)
	if err != nil {
		t.Fatal(err)
	}
	f.freeze(saved, slot, raw)
}

// plan 同一单允许多份资料页，槽位及命令按件分开。
func (f *fixture21) plan(raw []byte, slot, ext string) UploadPlan {
	p := plan20(raw)
	p.Extension, p.Category = ext, slot
	p.Command += int64(len(f.set.Files))
	if slot == "ID_INFO" {
		p.Sequence = int32(len(f.set.Files)) + 1
	}
	return p
}

// freeze 仅冻结不可变单人副本，版本从原件取得。
func (f *fixture21) freeze(saved UploadedAsset, slot string, raw []byte) {
	f.set.Files = append(f.set.Files, per.Original{ID: saved.ID, Edition: saved.Edition, Secret: saved.Ref.ID, UID: saved.Ref.UID, Category: slot, Scope: slot})
	f.bodies[saved.ID] = raw
}

// image21 合成合法的小幅图片。
func image21(t *testing.T, ext string) []byte {
	pic := image.NewRGBA(image.Rect(0, 0, 12, 12))
	var buf bytes.Buffer
	var err error
	if ext == "png" {
		err = png.Encode(&buf, pic)
	} else {
		err = jpeg.Encode(&buf, pic, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// request 按已核的单据、步骤和来源选择一件原件。
func (f *fixture21) request(n int) per.ViewRequest {
	item := f.set.Files[n]
	return per.ViewRequest{Route: f.grant.Route, Asset: item.ID, Edition: item.Edition}
}

// start 另一连接必须能看到授准，授准前绝不能得到内容。
func (f *fixture21) start(t *testing.T, n int) per.ViewTicket {
	t.Helper()
	q := f.request(n)
	d, err := f.repo.Start(f.ctx, q)
	defer clear(d.Bytes)
	if err != nil || !bytes.Equal(d.Bytes, f.bodies[q.Asset]) || d.Ticket.Request != q || d.Ticket.ReadKey == "" {
		t.Fatal("原件未获授权", err)
	}
	row := f.repo.Store.DB.HcmPerViewLog.Query().Where(v.ReadKey(d.Ticket.ReadKey)).OnlyX(f.ctx)
	if row.Phase != "GRANTED" || row.AssetID == nil || *row.AssetID != q.Asset || row.TraceKey == "" || row.SetDigest == nil {
		t.Fatal("未提交逐件授准")
	}
	return d.Ticket
}

// require 模拟在 0015 的同意事务内重建集合并核准。
func (f *fixture21) require(t *testing.T, want bool) {
	t.Helper()
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := f.repo.RequireViewed(f.ctx, tx, f.grant.Route)
	if tx.Rollback() != nil || (got == nil) != want || !want && !errors.Is(got, flow.ErrIncomplete) {
		t.Fatal("核看资格不符", got)
	}
}

// view 传输和客户端确认分别提交。
func (f *fixture21) view(t *testing.T, n int) per.ViewTicket {
	ticket := f.start(t, n)
	if f.repo.Returned(f.ctx, ticket) != nil || f.repo.Shown(f.ctx, ticket) != nil {
		t.Fatal("完整回执不能登记")
	}
	return ticket
}

// TestPER0021Evidence 两件必须各有同一个查阅键的三阶段证明。
func TestPER0021Evidence(t *testing.T) {
	f := originals21(t)
	f.require(t, false)
	first := f.transmit(t)
	if f.repo.Shown(f.ctx, first) != nil {
		t.Fatal("展示未记入")
	}
	f.require(t, false)
	second := f.view(t, 1)
	if first.ReadKey == second.ReadKey || f.repo.Store.DB.HcmPerViewLog.Query().CountX(f.ctx) != 6 {
		t.Fatal("逐件证明重复或缺失")
	}
	f.require(t, true)
}

// TestPER0021ViewedFault 已完整核看后，日志查询失败不能伪装成缺少核看凭据。
func TestPER0021ViewedFault(t *testing.T) {
	f := originals21(t)
	f.view(t, 0)
	f.view(t, 1)
	f.require(t, true)
	// 仅阻断原件核看日志的真实查询，其余锁内校验照常执行。
	f.repo.Store.DB.HcmPerViewLog.Intercept(ent.InterceptFunc(func(ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(context.Context, ent.Query) (ent.Value, error) {
			return nil, errors.New("合成核看日志读取故障")
		})
	}))
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := f.repo.RequireViewed(f.ctx, tx, f.grant.Route)
	if tx.Rollback() != nil || !errors.Is(got, errSecretFault) {
		t.Fatal("核看日志查询失败未保留依赖故障分类", got)
	}
}

// transmit 未传完禁止确认，传完但未确认亦不具备核看凭据。
func (f *fixture21) transmit(t *testing.T) per.ViewTicket {
	first := f.start(t, 0)
	if f.repo.Shown(f.ctx, first) == nil {
		t.Fatal("没有完整传送却登记已看")
	}
	if f.repo.Returned(f.ctx, first) != nil {
		t.Fatal("传输未记入")
	}
	f.require(t, false)
	return first
}

// TestPER0021Rollback 授准被拒或提交中断不返回任何字节。
func TestPER0021Rollback(t *testing.T) {
	f := originals21(t)
	f.repo.Store.DB.HcmPerViewLog.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, errors.New("synthetic-write") })
	})
	f.denied(t, f.request(0))
	if f.repo.Store.DB.HcmPerViewLog.Query().CountX(f.ctx) != 0 {
		t.Fatal("异常留痕没有回滚")
	}
}

// denied 资料不匹配或授权不完整。
func (f *fixture21) denied(t *testing.T, q per.ViewRequest) {
	t.Helper()
	if d, err := f.repo.Start(f.ctx, q); err == nil || d.Bytes != nil || d.Ticket.ReadKey != "" {
		t.Fatal("拒绝仍泄漏原件或键")
	}
}

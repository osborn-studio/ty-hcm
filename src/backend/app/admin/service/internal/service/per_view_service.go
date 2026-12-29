// 原件传输不缓存正文，分块重验，不把完整传输等同于已核看。
package service

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ViewStore 授准、传输及展示各自独立提交，失去权限不再发出下一块。
type ViewStore interface {
	Start(context.Context, per.ViewRequest) (per.ViewContent, error)
	Continue(context.Context, per.ViewTicket) (time.Time, error)
	Returned(context.Context, per.ViewTicket) error
	Failed(context.Context, per.ViewTicket) error
	Shown(context.Context, per.ViewTicket) error
}

// ViewService 在原件交付边界接入实时复核，不装配旧草稿下载。
type ViewService struct {
	Store ViewStore // 受控资料库
}

// ViewWriter 必须同步交付并遵守取消、截止，禁止留存切片或先排入缓存再报成功。
type ViewWriter func(context.Context, []byte) (int, error)

// errView 对外不提示是否存在目标或具体哪一项资格失效。
var errView = errors.New("原件当前不可核看")

// Download 仅在首末两笔记录都提交后向调用者交出查阅键。
func (s ViewService) Download(ctx context.Context, q per.ViewRequest, send ViewWriter) (string, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return "", errView
	}
	key, err := s.download(ctx, q, send)
	if err != nil {
		return "", viewFailure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		return "", errView
	}
	return key, nil
}

// download 第一次读取前已有授准凭据，任何中断都清除未交付的正文。
func (s ViewService) download(ctx context.Context, q per.ViewRequest, send ViewWriter) (string, error) {
	if s.Store == nil || send == nil || !q.Valid() || ctx.Err() != nil {
		return "", errView
	}
	d, err := s.Store.Start(ctx, q)
	defer clear(d.Bytes)
	if err != nil || d.Ticket.Request != q || d.Ticket.ReadKey == "" {
		return "", errors.Join(errView, err)
	}
	return s.deliver(ctx, d, send)
}

// deliver 不允许部分写入或提交失败后的展示回执。
func (s ViewService) deliver(ctx context.Context, d per.ViewContent, send ViewWriter) (string, error) {
	complete := false
	defer func() {
		if !complete {
			s.abort(ctx, d.Ticket)
		}
	}()
	// 已授准的传输即使未发出首块也需要记录中断。
	if len(d.Bytes) == 0 || len(d.Bytes) > per.MaterialLimit {
		return "", errView
	}
	if err := s.transfer(ctx, d, send); err != nil {
		return "", err
	}
	if err := s.Store.Returned(ctx, d.Ticket); err != nil {
		return "", err
	}
	complete = true
	return d.Ticket.ReadKey, nil
}

// abort 连接中断时仍给失败事件一个独立的有界提交机会，失败也不会交出查阅键。
func (s ViewService) abort(ctx context.Context, ticket per.ViewTicket) {
	audit, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.Store.Failed(audit, ticket); err != nil {
		_ = viewFailure(audit, err)
	}
}

// transfer 每一块都须重核。上一块已经发出不能成为续传授权。
func (s ViewService) transfer(ctx context.Context, d per.ViewContent, send ViewWriter) error {
	for len(d.Bytes) > 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		until, err := s.Store.Continue(ctx, d.Ticket)
		if err != nil {
			return err
		}
		// 限制容量，单次写入无法读取下一段。
		n := min(perstore.ChunkSize, len(d.Bytes))
		if err = send.chunk(ctx, until, d.Bytes[:n:n]); err != nil {
			return err
		}
		d.Bytes = d.Bytes[n:]
	}
	return ctx.Err()
}

// chunk 有效期取授权与用途的最早截止，短写不得算作完整传输。
func (send ViewWriter) chunk(ctx context.Context, until time.Time, b []byte) error {
	if !until.IsZero() {
		bounded, cancel := context.WithDeadline(ctx, until)
		defer cancel()
		ctx = bounded
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// 写入期间到期或断开也不能签完整回执。
	n, err := send(ctx, b)
	if err != nil || n != len(b) {
		return errors.Join(errView, err)
	}
	return ctx.Err()
}

// Displayed 仅处理客户端确认已经完整展示的审批或核验原件。
func (s ViewService) Displayed(ctx context.Context, t per.ViewTicket) error {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return errView
	}
	purpose := t.Request.Route.Purpose
	if s.Store == nil || !t.Request.Valid() || ctx.Err() != nil || (purpose != "APPROVAL" && purpose != "VERIFY" && purpose != "DETAIL" && purpose != "SELF") || t.ReadKey == "" {
		return viewFailure(ctx, errView)
	}
	// 仓储重验当前完整来源并锁定本次应看的原件。
	if err = s.Store.Shown(ctx, t); err != nil {
		_ = viewFailure(ctx, err)
		if errors.Is(err, data.ErrViewProof) {
			return roles.ErrConflict
		}
		return errView
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		return errView
	}
	return nil
}

// ViewReceipt 一次查看的完整内容、媒体信息和查阅键，调用方负责清空正文。
type ViewReceipt struct {
	Key       string // 本次查阅键，仅用于同一件的展示回执
	Extension string // 归单时验真的扩展名
	Content   []byte // 已验真正文
}

// Receive 为返回体内联的核验入口缓冲交付；完整取回后才登记已返回。
func (s ViewService) Receive(ctx context.Context, q per.ViewRequest) (ViewReceipt, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return ViewReceipt{}, errView
	}
	if s.Store == nil || !q.Valid() || ctx.Err() != nil {
		return ViewReceipt{}, viewFailure(ctx, errView)
	}
	// 先逐件授准并完整取回，长度和题目都须与原请求一致。
	d, err := s.Store.Start(ctx, q)
	if err != nil || d.Ticket.Request != q || d.Ticket.ReadKey == "" || len(d.Bytes) == 0 || len(d.Bytes) > per.MaterialLimit {
		clear(d.Bytes)
		return ViewReceipt{}, viewFailure(ctx, errors.Join(errView, err))
	}
	return s.returned(ctx, d)
}

// returned 与分块交付同一提交语义：完整取出后才算已返回。
func (s ViewService) returned(ctx context.Context, d per.ViewContent) (ViewReceipt, error) {
	if err := s.Store.Returned(ctx, d.Ticket); err != nil {
		s.abort(ctx, d.Ticket)
		clear(d.Bytes)
		return ViewReceipt{}, viewFailure(ctx, err)
	}
	// 采集成功后才向调用方发出本次查阅键。
	if perlog.Record(ctx, "OK", nil) != nil {
		clear(d.Bytes)
		return ViewReceipt{}, errView
	}
	return ViewReceipt{Key: d.Ticket.ReadKey, Extension: d.Extension, Content: d.Bytes}, nil
}

// materialMedia 只从已验真的规范扩展名给出媒体类型。
func materialMedia(extension string) string {
	switch extension {
	case "pdf":
		return "application/pdf"
	case "png":
		return "image/png"
	case "jpeg":
		return "image/jpeg"
	}
	return ""
}

// viewFailure 只记录允许的安全类别。
func viewFailure(ctx context.Context, err error) error {
	code := "FAILED"
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code = "TIMEOUT"
	}
	// 采集失败时仍只返回同一个安全错误。
	_ = perlog.Record(ctx, code, errView)
	return errView
}

// PersonnelOriginals 按当前登录请求取得核看服务，不向旧下载入口开放新原件。
func (s *Platform) PersonnelOriginals(ctx context.Context) (ViewService, error) {
	w, err := s.workflow(ctx, "PER")
	if err != nil {
		return ViewService{}, errView
	}
	a, ok := w.ApprovalViews.(directory.OriginalAccess)
	if !ok || a.Store.EntryMaterials(int64(w.Editor.Actor.TenantID), "ASSET") != nil {
		return ViewService{}, personnelFailure(errView)
	}
	return ViewService{Store: a.Repo()}, nil
}

// entryOriginals 核验原件复用审批原件的仓储与选账，只换用核验职责的定位。
func entryOriginals(w directory.Workflow) (directory.EntryOriginalAccess, error) {
	a, ok := w.ApprovalViews.(directory.OriginalAccess)
	if !ok || a.Store.Keys == nil || a.Store.EntryMaterials(int64(w.Editor.Actor.TenantID), "ASSET") != nil {
		return directory.EntryOriginalAccess{}, errView
	}
	return directory.EntryOriginalAccess{OriginalAccess: a}, nil
}

// approvalOriginals 审批原件只由已装配的材料服务提供，不回落旧下载入口。
func approvalOriginals(w directory.Workflow) (directory.OriginalAccess, error) {
	a, ok := w.ApprovalViews.(directory.OriginalAccess)
	if !ok || a.Store.Keys == nil || a.Store.EntryMaterials(int64(w.Editor.Actor.TenantID), "ASSET") != nil {
		return directory.OriginalAccess{}, errView
	}
	return a, nil
}

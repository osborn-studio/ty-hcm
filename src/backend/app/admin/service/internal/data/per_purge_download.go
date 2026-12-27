// 归单材料按块核权，不签发可独立复用的直链，不缓存明文。
package data

import (
	"bytes"
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// DownloadChunk 每次只交付当前一块。下载资格由原业务调用方按 DOWNLOAD 独立复核。
func (r SecretRepo) DownloadChunk(ctx context.Context, q SecretRead, offset int) ([]byte, error) {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return nil, errSecret
	}
	if offset < 0 || offset%perstore.ChunkSize != 0 || q.Ref.Item != "ASSET" || q.Purpose != "DOWNLOAD" {
		return nil, secretFailure(ctx, errSecret)
	}
	body, err := r.download(ctx, q)
	if err != nil {
		return nil, secretFailure(ctx, err)
	}
	defer clear(body)
	// 清除内存中的其余部分，调用方只能取得本块。
	if offset >= len(body) || ctx.Err() != nil || perlog.Record(ctx, "OK", nil) != nil {
		return nil, errSecret
	}
	return bytes.Clone(body[offset:min(offset+perstore.ChunkSize, len(body))]), nil
}

// download 复用原件版号、摘要、实时期限、登录资格和提交前后的查阅审计。
func (r SecretRepo) download(ctx context.Context, q SecretRead) ([]byte, error) {
	if r.DB == nil || r.Keys == nil || r.Authorize == nil || q.User <= 0 || q.Binding <= 0 || q.Book <= 0 || q.Scope == "" || q.Ref.Tenant != r.Keys.tenant {
		return nil, errSecret
	}
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	return r.authorizedRead(ctx, tx, q)
}

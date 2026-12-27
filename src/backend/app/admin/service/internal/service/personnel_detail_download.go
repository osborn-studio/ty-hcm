// 0062 沿用 0021 的流式交付，普通详情不提供审批展示回执，不走旧草稿下载。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// DetailDownload 仅持有本次打开的已获权原单和按登录账号装配的实时核验器。
type DetailDownload struct {
	Original directory.DetailView // 本人工作对应的原版
	Source   data.ViewRepo        // 持锁读取原版、重验详情字段授权与用途
}

// Download 交付前、每个分块和回执均由公共服务核验。查阅键不发给详情调用方。
func (d DetailDownload) Download(ctx context.Context, q per.ViewRequest, send ViewWriter) error {
	file, err := d.Original.OriginalFile(q)
	if err != nil {
		return errView
	}
	repo, err := data.DetailFile(d.Source, q, file)
	if err != nil {
		return errView
	}
	_, err = (ViewService{Store: repo}).Download(ctx, q, send)
	return err
}

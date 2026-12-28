// 正式服务仅在此处装配人事企业密钥。旧版独立服务与合成夹具不主动读取库外文件。
package server

import (
	"errors"
	"net/http"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/service"
)

// MaterialWiring 装配前一次核齐资料期限、范围和跨进程删除互斥。
type MaterialWiring struct {
	Uses data.UseGuard     // 0055 逐份期限和混件范围
	Jobs data.MaterialJobs // 0020 临时分块互斥
}

// PersonnelMaterials 正式装配不代替退钥、清扫调度和各次业务授权。
func PersonnelMaterials() MaterialWiring {
	return MaterialWiring{Uses: data.RetentionRepo{}.Uses(), Jobs: data.MaterialJobs{WithParts: perstore.WithMaterialParts}}
}

// NewPersonnelHTTP 沿用原独立启动签名，与 Wire 共用构造和启动校验。
func NewPersonnelHTTP(svc *service.Platform, db *ent.Client, keys *data.PersonnelKeys) *khttp.Server {
	srv, err := PersonnelServer(svc, db, keys, PersonnelMaterials())
	if err != nil {
		panic(err)
	}
	return srv
}

// PersonnelServer 正式启动在路由注册前报错，不能把依赖缺失当作查无原件。
func PersonnelServer(svc *service.Platform, db *ent.Client, keys *data.PersonnelKeys, w MaterialWiring) (*khttp.Server, error) {
	if svc == nil || db == nil || keys == nil || w.Uses.Clock == nil || w.Uses.Scopes == nil || w.Jobs.WithParts == nil {
		return nil, errors.New("人员材料仓储缺少企业目录、用途计期、范围核对或分块互斥")
	}
	svc.Database = db
	previous := svc.Materials
	svc.Materials = func(tenant int64) data.SecretRepo {
		repo := data.SecretRepo{Reviewers: directory.DispatchNameReviewers}
		if previous != nil {
			repo = previous(tenant)
		}
		repo.DB, repo.Keys = db, keys.Tenant(tenant)
		return w.configure(repo)
	}
	// 密封与业务仓储沿用同一企业目录。
	return newHTTP(svc, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := perstore.WithEnterpriseVault(r.Context(), keys)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}), nil
}

// configure 保留业务方为本次会话安装的查阅和导出授权，后台调度不可由 HTTP 伪造。
func (w MaterialWiring) configure(repo data.SecretRepo) data.SecretRepo {
	if repo.Uses.Clock == nil || repo.Uses.Scopes == nil {
		repo.Uses = w.Uses
	}
	if repo.Jobs.WithParts == nil {
		repo.Jobs.WithParts = w.Jobs.WithParts
	}
	return repo
}

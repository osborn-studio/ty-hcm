// 正式服务仅在此处装配人事企业密钥。旧版独立服务与合成夹具不主动读取库外文件。
package server

import (
	"errors"
	"net/http"
	"os"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/startstage"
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
	// 监听地址或时限无效时不装配任何设施，直接停止启动。
	at, err := personnelSite(svc.Directory() != nil)
	if err != nil {
		return nil, err
	}
	svc.Database = db
	// 保留原有的材料配置，只补上数据库和本企业的密钥。
	previous := svc.Materials
	svc.Materials = func(tenant int64) data.SecretRepo {
		repo := data.SecretRepo{Reviewers: directory.DispatchNameReviewers}
		if previous != nil {
			repo = previous(tenant)
		}
		repo.DB, repo.Keys = db, keys.Tenant(tenant)
		return w.configure(repo)
	}
	return newHTTP(svc, at, enterpriseVault(keys)), nil
}

// personnelSite 读取监听地址和收请求时限，写错时附上各自的启动代号。
func personnelSite(directory bool) (site, error) {
	addr, err := listenAddress(os.Getenv, directory)
	if err != nil {
		return site{}, startstage.Mark(startstage.Listen, err)
	}
	limits, err := readTimeouts(os.Getenv)
	return site{addr: addr, limits: limits}, startstage.Mark(startstage.Config, err)
}

// enterpriseVault 让密封与业务仓储在每个请求中沿用同一企业目录。
func enterpriseVault(keys *data.PersonnelKeys) khttp.FilterFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := perstore.WithEnterpriseVault(r.Context(), keys)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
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

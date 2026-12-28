// 密钥维护命令与清理线共用同一任务提供方和事务外分块互斥装配。
package main

import (
	"context"
	"crypto/ed25519"
	"regexp"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// maintSignKey 只从部署环境读取受控签发公钥，清单自报的公钥不参与验签。
func maintSignKey(env func(string) string) (ed25519.PublicKey, error) {
	if env == nil {
		return nil, errMaintGate
	}
	raw, err := decodeMaintKey(env("PLAT_PER_SIGN_KEY"), ed25519.PublicKeySize)
	if err != nil {
		return nil, errMaintGate
	}
	return ed25519.PublicKey(raw), nil
}

// maintItemCode 与密钥登记使用同一用途格式，拒绝任意表名或路径。
var maintItemCode = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,23}$")

// maintKeyScope 绑定已核操作人与本次旧钥范围。
type maintKeyScope struct {
	Operator maintOperator   // 平台身份条件。
	Edition  data.KeyEdition // 企业、用途和旧版本。
}

// maintSecretRepo 装配维护仓储：退钥任务取正式登记来源，临时件共用删除互斥。
func maintSecretRepo(db *localdb.Database, keys *data.PersonnelKeys, tenant int64) (data.SecretRepo, error) {
	if db == nil || keys == nil || tenant <= 0 {
		return data.SecretRepo{}, errMaintGate
	}
	ring := keys.Tenant(tenant)
	if ring == nil {
		return data.SecretRepo{}, errMaintGate
	}
	jobs := data.MaterialJobs{Retire: data.RegisteredRetire, WithParts: perstore.WithMaterialParts}
	return data.SecretRepo{DB: db.Client, Keys: ring, Jobs: jobs}, nil
}

// maintKeyObject 生成退钥与重封历史共用的范围键，不含任何密钥材料。
func maintKeyObject(e data.KeyEdition) string {
	return e.Item + "/" + strconv.FormatInt(int64(e.Version), 10)
}

// maintKeyScopeOf 校验并构造本次维护范围，平台身份和资料用途均须完整。
func maintKeyScopeOf(op maintOperator, tenantID int64, item string, version int32) (maintKeyScope, error) {
	if op.Username == "" || op.BookID <= 0 || tenantID <= 0 || !maintRequestKey(op.RequestKey) || !maintItemCode.MatchString(item) || version <= 0 {
		return maintKeyScope{}, errMaintInput
	}
	return maintKeyScope{Operator: op, Edition: data.KeyEdition{Tenant: tenantID, Item: item, Version: version}}, nil
}

// maintLoginScope 核验登录企业必须与命令范围一致。
func maintLoginScope(ctx context.Context, db *localdb.Database, scope maintKeyScope, io maintIO) (maintActor, error) {
	actor, err := maintLogin(ctx, db.Client, scope.Operator, io)
	if err != nil || actor.TenantID != scope.Edition.Tenant {
		return maintActor{}, errMaintAuth
	}
	return actor, nil
}

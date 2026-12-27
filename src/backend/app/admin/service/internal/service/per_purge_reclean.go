// 受控恢复复清只装配既有 PurgeRecovery，不新增第二套清单、封闭或删除规则。
package service

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PersonnelReclean 一次库外核准的隔离复清指令，所有内容均须匹配当前资料身份和版本。
type PersonnelReclean struct {
	DB    *ent.Client         // 隔离恢复库
	Keys  *data.PersonnelKeys // 已登记的企业密钥
	At    time.Time           // 本次维护时点
	Proof data.RestoreProof   // 快照外独立保管的连续清单
}

// Run 先补封闭再复清，连续水位和原回执由 PurgeRecovery 逐项复核。
func (j PersonnelReclean) Run(ctx context.Context) error {
	key := j.Proof.Seal.Key
	if j.DB == nil || j.Keys == nil || j.At.IsZero() || key.Tenant <= 0 || key.ID <= 0 || key.UID == "" || key.Item == "" {
		return roles.ErrInvalid
	}
	repo := data.PurgeAssembly(j.DB, j.Keys, key.Tenant, j.At)
	if repo.Store.Keys == nil {
		return roles.ErrForbidden
	}
	job := data.PurgeRecovery{Repo: repo, Latest: func(context.Context, *ent.Tx, per.PurgeKey) (data.RestoreProof, error) {
		return j.Proof, nil
	}}
	return job.Reclean(ctx, key)
}

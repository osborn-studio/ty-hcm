// 正式发单的前置由双人启用取得，所有原件、金额和核对理由沿用企业密钥目录。
package server_test

import (
	"crypto/rand"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
)

// keysFormal0037 每一用途单独密封，新开放的服务沿同一企业目录读取。
func keysFormal0037(t *testing.T, items ...string) *data.PersonnelKeys {
	t.Helper()
	keys, err := data.LoadPersonnelKeys(formalKeyFile0037(t, items...))
	ensure(t, err)
	return keys
}

// formalKeyFile0037 合成企业共用匹配键，不同资料用途各自密封。
func formalKeyFile0037(t *testing.T, items ...string) string {
	t.Helper()
	k := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.MatchKey[:])
	rows := make([]keyRow19, 0, len(items))
	for _, item := range items {
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, keyRow19{item, k})
	}
	defer clear(rows)
	return vaultFile19(t, rows)
}

// manager0037 从同一账套首份正式工作取上级和可核准的主岗，后续新单共用。
func (x *formal0037) manager0037(t *testing.T) data.IssuePosition {
	t.Helper()
	if x.supervisor == "" {
		job := openFirst60(t, x)
		db, ctx := x.db.Client, x.ctx
		x.supervisor = db.HcmPerPerson.GetX(ctx, job.PersonID).PersonKey
		x.primary = db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(job.ID), hcmpersegment.Kind("PRIMARY")).OnlyIDX(ctx)
	}
	return data.IssuePosition{Tenant: 1, Book: x.book.ID, Store: 4001, Post: x.post, Segments: []int64{x.primary}}
}

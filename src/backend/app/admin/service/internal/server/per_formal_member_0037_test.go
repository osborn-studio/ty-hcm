// 正式发单的前置由双人启用取得，所有原件、金额和核对理由沿用企业密钥目录。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// keysFormal0037 每一用途单独密封，新开放的服务沿同一企业目录读取。
func keysFormal0037(t *testing.T, items ...string) *data.PersonnelKeys {
	t.Helper()
	rows := keyRows0034(t, items...)
	defer clear(rows)
	return formalKeysFromRows0037(t, rows)
}

// formalKeysFromRows0037 通过正式登记入口装配指定的合成用途，保留与识别用例相同的密钥。
func formalKeysFromRows0037(t *testing.T, rows []data.SecretKey) *data.PersonnelKeys {
	t.Helper()
	keys, err := data.LoadPersonnelKeys(formalKeyFile0037(t, rows))
	ensure(t, err)
	return keys
}

// formalKeyFile0037 把合成企业的用途登记转成正式装配使用的临时文件。
func formalKeyFile0037(t *testing.T, keys []data.SecretKey) string {
	t.Helper()
	rows := make([]keyRow19, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, keyRow19{k.Item, k.Keys})
	}
	defer clear(rows)
	return vaultFile19(t, rows)
}

// manager0037 从同一账套首份正式工作取上级和可核准的主岗，后续新单共用。
func (x *formal0037) manager0037(t *testing.T) data.IssuePosition {
	t.Helper()
	if x.supervisor == "" {
		// 启用夹具的模拟计期只在开立上级时使用，后续核查恢复正式用途。
		prior := x.store.Uses
		job := openFirst60(t, x)
		x.store.Uses = prior
		db, ctx := x.db.Client, x.ctx
		x.supervisor = db.HcmPerPerson.GetX(ctx, job.PersonID).PersonKey
		x.primary = db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(job.ID), hcmpersegment.Kind("PRIMARY")).OnlyIDX(ctx)
	}
	return data.IssuePosition{Tenant: 1, Book: x.book.ID, Store: 4001, Post: x.post, Segments: []int64{x.primary}}
}

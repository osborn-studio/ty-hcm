// 详情只使用 0021 的普通查阅，原单复核、原件授予和传输结束均不得取得审批核看凭据。
package data

import (
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0062File 同一修订正反面独立下载。申请一面不能取得另一面，撤权不再交付。
func TestPER0062File(t *testing.T) {
	f := originals21(t)
	f.grant.Route = ordinary21("DETAIL")
	q := f.request(0)
	repo, err := DetailFile(f.repo, q, f.set.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	f.repo = repo
	ticket := f.start(t, 0)
	if f.repo.Returned(f.ctx, ticket) != nil || f.repo.Shown(f.ctx, ticket) == nil {
		t.Fatal("普通查阅不得形成审批核看")
	}
	// 旧申请不可借用同一单上的其余文件。
	f.denied(t, f.request(1))
	q.Edition++
	f.denied(t, q)
	f.grant.Allowed = false
	f.denied(t, f.request(0))
}

// TestPER0062FileChanged 续传也重验原单，换用途、换密文、重复附件和撤权均阻断。
func TestPER0062FileChanged(t *testing.T) {
	f := originals21(t)
	f.grant.Route = ordinary21("DETAIL")
	q := f.request(0)
	original := f.set.Files[0]
	repo, err := DetailFile(f.repo, q, original)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = repo
	ticket := f.start(t, 0)
	// 最初已授准，下一块仍须核对密文身份。
	f.set.Files[0].UID = "other"
	if _, err = repo.Continue(f.ctx, ticket); err == nil {
		t.Fatal("换件后仍能续传")
	}
	f.denied(t, q)
	// 同样的文件定位也不得更换获权用途或出现两次。
	f.set.Files[0] = original
	f.set.Files[0].Scope = "another"
	f.denied(t, q)
	f.set.Files = []per.Original{original, original}
	f.denied(t, q)
}

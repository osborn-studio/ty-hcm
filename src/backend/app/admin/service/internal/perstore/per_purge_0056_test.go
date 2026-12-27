// 实际材料目录只放合成对象，校验缺失、漂移及链接均不能导致误删。
package perstore

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// object56 仅使用临时私有根和合成随机键。
func object56(t *testing.T) (per.PurgeOrder, string) {
	dir := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	body := []byte("synthetic-physical")
	o := per.PurgeOrder{Key: per.PurgeKey{Tenant: 1, ID: 3, Item: "ASSET", UID: rand.Text(), Epoch: 1}, Version: 3,
		Object: rand.Text(), Size: uint64(len(body)), Digest: digest(body), Action: per.PurgeSend}
	file := filepath.Join(dir, o.Object)
	if err := os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	return o, file
}

// TestPER0056Object 核对存在不能替代删除，确认已失去的外置件可补回执。
func TestPER0056Object(t *testing.T) {
	o, file := object56(t)
	local := PurgeObjects{}
	q := o
	q.Action = per.PurgeCheck
	if v, err := local.Probe(t.Context(), q); err != nil || v != per.PurgeUnknown {
		t.Fatal("只查存在时不应确认删除或已拒")
	}
	if _, err := local.Erase(t.Context(), q); err == nil {
		t.Fatal("查询票据用于外删")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("查证删除了文件")
	}
	// 确保查询本身从未改动物理件。
	verifyRemoval56(t, local, o, q)
}

// verifyRemoval56 首次删除成功，随后仅查一次。
func verifyRemoval56(t *testing.T, local PurgeObjects, o, q per.PurgeOrder) {
	if v, err := local.Erase(t.Context(), o); err != nil || v != per.PurgeAbsent {
		t.Fatal("受控文件未删除")
	}
	if v, err := local.Probe(t.Context(), q); err != nil || v != per.PurgeAbsent {
		t.Fatal("删除后未按原定位查证")
	}
}

// TestPER0056Mismatch 摘要漂移、软链接和目录穿越均保留原件。
func TestPER0056Mismatch(t *testing.T) {
	o, file := object56(t)
	local := PurgeObjects{}
	bad := o
	bad.Digest = digest([]byte("synthetic-other"))
	if _, err := local.Erase(t.Context(), bad); err == nil {
		t.Fatal("摘要漂移仍删除")
	}
	bad.Object = "../" + o.Object
	if _, err := local.Erase(t.Context(), bad); err == nil {
		t.Fatal("键越界")
	}
	checkLink56(t, o, file)
}

// checkLink56 即使链接指向正确内容也不是原件。
func checkLink56(t *testing.T, o per.PurgeOrder, file string) {
	local := PurgeObjects{}
	link := o
	link.Object = rand.Text()
	path := filepath.Join(filepath.Dir(file), link.Object)
	if os.Symlink(file, path) != nil {
		t.Fatal("链接创建失败")
	}
	if _, err := local.Erase(t.Context(), link); err == nil {
		t.Fatal("删除链接")
	}
	// 两份目录项均须保留。
	if _, err := os.Lstat(path); err != nil {
		t.Fatal("链接未保留")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("原件被删除")
	}
}

// TestPER0056MissingRoot 无法访问私有库时不得把失联解释成文件已经不存在。
func TestPER0056MissingRoot(t *testing.T) {
	o, file := object56(t)
	o.Action = per.PurgeCheck
	t.Setenv("PLAT_PER_MATERIAL_DIR", filepath.Join(filepath.Dir(file), "synthetic-absent"))
	result, err := (PurgeObjects{}).Probe(t.Context(), o)
	if err == nil || result != per.PurgeUnknown {
		t.Fatal("材料库丢失误认已清除")
	}
}

// TestPER0056SealedRequest 只有查见原物尚在且获独立的旧请求封止证明才允许重判。
func TestPER0056SealedRequest(t *testing.T) {
	o, file := object56(t)
	o.Action = per.PurgeCheck
	local := PurgeObjects{Refused: func(_ context.Context, got per.PurgeOrder) (bool, error) {
		return got == o, nil
	}}
	if result, err := local.Probe(t.Context(), o); err != nil || result != per.PurgeRefused {
		t.Fatal("未采信本版请求的封止证明")
	}
	// 同一证明不能覆盖另一投递，物理现状优先。
	checkWrong56(t, local, o)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if result, err := local.Probe(t.Context(), o); err != nil || result != per.PurgeAbsent {
		t.Fatal("未先查明对象现状")
	}
}

// checkWrong56 改动投递副本，证明仍持有原投递版本。
func checkWrong56(t *testing.T, local PurgeObjects, other per.PurgeOrder) {
	other.Version++
	if result, err := local.Probe(t.Context(), other); err != nil || result != per.PurgeUnknown {
		t.Fatal("错版封止证明放行")
	}
}

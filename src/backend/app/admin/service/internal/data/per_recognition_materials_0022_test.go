// 后台识别在领取和取图前按企业核对每一种用途密钥，缺任一种都不领取、不解密。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// materialsItems22 后台识别依次用到的五种用途：照片、比对录入值（证件号、姓名、银行卡）和识别结果。
var materialsItems22 = []string{"ASSET", "ID", "NAME", "CARD", "READING"}

// TestPER0022RecognitionMaterials 五种用途齐全才通过，缺任一种、整本缺失或企业不符都判为不齐。
func TestPER0022RecognitionMaterials(t *testing.T) {
	if err := RecognitionMaterials(materialsRepo22(t, materialsItems22...), 1); err != nil {
		t.Fatal("五种用途齐全仍判为不齐")
	}
	for _, missing := range materialsItems22 {
		t.Run(missing, func(t *testing.T) { checkMaterialsMissing22(t, missing) })
	}
	checkMaterialsFault22(t)
}

// materialsRepo22 只装配密钥簿、数据库占位和计期守卫的隔离仓储。
func materialsRepo22(t *testing.T, items ...string) SecretRepo {
	t.Helper()
	keys, err := NewSecretKeys(keys19(items...))
	if err != nil {
		t.Fatal(err)
	}
	return SecretRepo{DB: &ent.Client{}, Keys: keys, Uses: UseGuard{Clock: clock56(PurgeKeep), Scopes: scope56}}
}

// checkMaterialsMissing22 只去掉一种用途并多登记一种无关用途，仍判为不齐。
func checkMaterialsMissing22(t *testing.T, missing string) {
	t.Helper()
	var kept []string
	for _, item := range materialsItems22 {
		if item != missing {
			kept = append(kept, item)
		}
	}
	if err := RecognitionMaterials(materialsRepo22(t, append(kept, "NOTE")...), 1); err == nil {
		t.Fatalf("缺少用途 %s 仍判为齐全", missing)
	}
}

// checkMaterialsFault22 整本缺失、企业不符、缺数据库或缺计期守卫都不判为齐全。
func checkMaterialsFault22(t *testing.T) {
	t.Helper()
	ready := materialsRepo22(t, materialsItems22...)
	noKeys, noDB, noUses := ready, ready, ready
	noKeys.Keys, noDB.DB, noUses.Uses = nil, nil, UseGuard{}
	for name, r := range map[string]SecretRepo{"keys-missing": noKeys, "db-missing": noDB, "uses-missing": noUses} {
		if err := RecognitionMaterials(r, 1); err == nil {
			t.Fatalf("%s 仍判为齐全", name)
		}
	}
	// 不能借用其他企业的密钥簿。
	if err := RecognitionMaterials(ready, 2); err == nil {
		t.Fatal("借用其他企业密钥簿仍判为齐全")
	}
	checkRecognitionRepoMaterials22(t, ready)
}

// checkRecognitionRepoMaterials22 后台仓储领取和取图前核对，前景人工核验和提示回读不依赖识别结果用途。
func checkRecognitionRepoMaterials22(t *testing.T, ready SecretRepo) {
	t.Helper()
	j := per.PhotoRequest{Tenant: 1}
	partial := ready
	partial.Keys = materialsRepo22(t, "ASSET", "ID", "NAME", "CARD").Keys
	if err := (RecognitionRepo{Store: ready, job: true}).materials(j); err != nil {
		t.Fatal("后台仓储五种用途齐全仍判为不齐")
	}
	if err := (RecognitionRepo{Store: partial, job: true}).materials(j); err == nil {
		t.Fatal("后台仓储缺少识别结果用途仍可领取")
	}
	if err := (RecognitionRepo{Store: partial}).materials(j); err != nil {
		t.Fatal("前景人工核验被识别用途误拦")
	}
}

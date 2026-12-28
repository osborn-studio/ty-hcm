// 后台工作器领取前按企业核对每一种识别用途密钥，缺任一种不领取，每轮每企业报警一次，其他企业照常。
package service

import (
	"bytes"
	"crypto/rand"
	"errors"
	"log"
	"strings"
	"sync/atomic"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// materialsItems22 后台识别依次用到的五种用途：照片、比对录入值（证件号、姓名、银行卡）和识别结果。
var materialsItems22 = []string{"ASSET", "ID", "NAME", "CARD", "READING"}

// materialsAlarm22 用途密钥不齐的固定报警分类前缀，后接企业号。
const materialsAlarm22 = "PER_RECOGNITION_MATERIALS_MISSING"

// TestPER0022WorkerMaterialsGate 领取前按企业核对每一种识别用途密钥，缺任一种或整本缺失都不进入领取，齐全的企业照常。
func TestPER0022WorkerMaterialsGate(t *testing.T) {
	for _, missing := range materialsItems22 {
		t.Run(missing, func(t *testing.T) {
			w := materialsWorker22(t, missing)
			// 缺一种用途的企业在领取前被拦下。
			if _, err := w.materials(tenantJob22(1)); !errors.Is(err, errRecognitionMaterials) {
				t.Fatalf("缺少用途 %s 未在领取前拦下: %v", missing, err)
			}
			checkOtherTenants22(t, w)
		})
	}
	// 整本密钥缺失同样拦下。
	checkOtherTenants22(t, checkWholeBookMissing22(t))
}

// checkWholeBookMissing22 整本密钥缺失的企业按用途密钥不齐拦下。
func checkWholeBookMissing22(t *testing.T) *RecognitionWorker {
	t.Helper()
	w := materialsWorker22(t, "READING")
	if _, err := w.materials(tenantJob22(3)); !errors.Is(err, errRecognitionMaterials) {
		t.Fatalf("整本密钥缺失未在领取前拦下: %v", err)
	}
	return w
}

// checkOtherTenants22 密钥齐全的其他企业拿到原仓储照常办理，未装配的仓储按部署缺失拒绝而不报警。
func checkOtherTenants22(t *testing.T, w *RecognitionWorker) {
	t.Helper()
	if store, err := w.materials(tenantJob22(2)); err != nil || store.Keys == nil || store.DB == nil {
		t.Fatalf("其他企业被本企业缺密钥连带拦下: %v", err)
	}
	if _, err := w.materials(tenantJob22(9)); !errors.Is(err, errRecognition) || errors.Is(err, errRecognitionMaterials) {
		t.Fatalf("未装配企业应按部署缺失拒绝: %v", err)
	}
}

// TestPER0022WorkerMaterialsRecheck 服务执行期间缺钥必须在返回时归为密钥报警，而非普通失败。
func TestPER0022WorkerMaterialsRecheck(t *testing.T) {
	full := materialsStore22(t, 1, materialsItems22...)
	partial := materialsStore22(t, 1, materialsWithout22("READING")...)
	var calls atomic.Int32
	w := &RecognitionWorker{Materials: func(int64) data.SecretRepo {
		if calls.Add(1) == 1 {
			return full
		}
		return partial
	}}
	err := w.runJob(t.Context(), tenantJob22(1))
	if !errors.Is(err, errRecognitionMaterials) || calls.Load() != 2 {
		t.Fatalf("执行期间缺钥未重新核对: err=%v calls=%d", err, calls.Load())
	}
}

// TestPER0022WorkerMaterialsAlarm 同一企业每轮只报一次固定分类，被拦下的任务不影响后续任务，其他失败不报警。
func TestPER0022WorkerMaterialsAlarm(t *testing.T) {
	base := materialsWorker22(t, "READING")
	var consulted atomic.Int32 // 按企业取仓储的次数
	w := &RecognitionWorker{Config: LocalRecognition{Enabled: true, Version: "synthetic", Slots: 2}, Materials: func(tenant int64) data.SecretRepo {
		consulted.Add(1)
		store := base.Materials(tenant)
		// 本例没有数据库，密钥齐全的企业 2 走到领取前因缺连接被拒。
		if tenant == 2 {
			store.DB = nil
		}
		return store
	}}
	jobs := []per.PhotoRequest{tenantJob22(1), tenantJob22(3), tenantJob22(1), tenantJob22(2), tenantJob22(3), tenantJob22(1)}
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	// 每个任务都被处理；本轮没有数据库，成功数为零。
	if n := w.dispatch(t.Context(), jobs); n != 0 || int(consulted.Load()) != len(jobs) {
		t.Fatalf("被拦下的任务中断了后续任务: n=%d consulted=%d", n, consulted.Load())
	}
	assertMaterialsAlarm22(t, logs.String())
}

// assertMaterialsAlarm22 缺密钥的两家企业各报一次且带企业号，密钥齐全的企业不报警。
func assertMaterialsAlarm22(t *testing.T, text string) {
	t.Helper()
	if strings.Count(text, materialsAlarm22) != 2 {
		t.Fatalf("每个缺密钥企业应各报一次警: %q", text)
	}
	for _, tenant := range []string{"1", "3"} {
		if strings.Count(text, materialsAlarm22+" tenant="+tenant) != 1 {
			t.Fatalf("企业 %s 的报警次数不对: %q", tenant, text)
		}
	}
	if strings.Contains(text, materialsAlarm22+" tenant=2") {
		t.Fatalf("密钥齐全的企业不应报警: %q", text)
	}
}

// materialsWorker22 按企业返回不同密钥簿：企业 1 缺一种用途，企业 2 齐全，企业 3 整本缺失，其余未装配。
// 密钥簿在测试协程内一次建好，工作协程里只做查找。
func materialsWorker22(t *testing.T, missing string) *RecognitionWorker {
	t.Helper()
	// 企业 1 缺一种用途，企业 2 五种齐全。
	partial := materialsStore22(t, 1, materialsWithout22(missing)...)
	full := materialsStore22(t, 2, materialsItems22...)
	// 企业 3 整本缺失，只保留资料守卫。
	none := readyRepo22()
	none.Keys = nil
	// 其余企业未装配仓储。
	return &RecognitionWorker{Materials: func(tenant int64) data.SecretRepo {
		switch tenant {
		case 1:
			return partial
		case 2:
			return full
		case 3:
			return none
		}
		return data.SecretRepo{}
	}}
}

// materialsWithout22 去掉一种用途后的清单。
func materialsWithout22(missing string) []string {
	var kept []string
	for _, item := range materialsItems22 {
		if item != missing {
			kept = append(kept, item)
		}
	}
	return kept
}

// materialsStore22 带资料守卫和指定企业密钥簿的隔离仓储，数据库只是占位。
func materialsStore22(t *testing.T, tenant int64, items ...string) data.SecretRepo {
	t.Helper()
	store := readyRepo22()
	store.Keys = materialsBook22(t, tenant, items...)
	return store
}

// materialsBook22 为指定企业生成一组独立随机密钥，同一企业匹配键一致。
func materialsBook22(t *testing.T, tenant int64, items ...string) *data.SecretKeys {
	t.Helper()
	var match [32]byte
	_, _ = rand.Read(match[:])
	rows := make([]data.SecretKey, 0, len(items))
	// 加密密钥按用途分离，匹配键全企业共用。
	for _, item := range items {
		k := envelope.EnvelopeKeys{Tenant: tenant, Version: 1, MatchKey: match}
		_, _ = rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, data.SecretKey{Item: item, Keys: k})
	}
	defer clear(rows)
	keys, err := data.NewSecretKeys(rows)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// tenantJob22 生成指定企业的合成任务。
func tenantJob22(tenant int64) per.PhotoRequest {
	j := job22()
	j.Tenant = tenant
	return j
}

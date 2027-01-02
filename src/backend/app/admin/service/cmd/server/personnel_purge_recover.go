// 恢复旧备份后再次清除：导出待签清单、离线签名、按清单逐件清除并收尾。
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// 清单和签名的固定错误。
var (
	errBundleFormat = errors.New("恢复清单格式无效")
	errBundleWrite  = errors.New("恢复清单没有写出，目标须是不存在的绝对路径")
	errSignOnline   = errors.New("签名只能在没有数据库配置的离线机器上执行")
	errSignKey      = errors.New("签名私钥无效，须是权限 600 的 Ed25519 私钥文件")
)

// recleanList 一家企业需要再次清除的资料。行号和校验值说明它对应哪一刻的记录。
type recleanList struct {
	Tenant int64          `json:"tenant"` // 企业
	Water  int64          `json:"water"`  // 水位
	No     int64          `json:"no"`     // 记录最后行号，原单件清单没有，为零
	Sum    string         `json:"sum"`    // 记录最后校验值
	Proofs []recleanProof `json:"proofs"` // 逐件清单，可以为空
}

// recleanBundle 多家企业的清单和签名。没有签名时是待签清单。
type recleanBundle struct {
	Lists     []recleanList `json:"lists"`               // 已签内容
	Signature string        `json:"signature,omitempty"` // 对 lists JSON 的 Base64 Ed25519 签名
}

// purgeExport 在隔离的旧库上对照记录，写出待签清单。只读业务资料。
func purgeExport(ctx context.Context, db *localdb.Database) error {
	log.Print("【人事资料-导出待签清单】请求={}")
	if !personnelWritesEnabled() {
		return purgeFailed(0, errors.New("导出清单未获本机写入资格"))
	}
	// 与再次清除使用同一道隔离停写门禁。
	if err := personnelRecleanGate(os.Getenv, ctx, db); err != nil {
		return purgeFailed(0, err)
	}
	out, err := exportLists(viewer.NewSystemViewerContext(ctx), db)
	if err != nil {
		return err
	}
	return writeBundle(os.Getenv("PLAT_PER_RECOVERY_DRAFT"), out)
}

// exportLists 每家企业一份清单，没有要清的也列出，供收尾使用。
func exportLists(ctx context.Context, db *localdb.Database) (recleanBundle, error) {
	var out recleanBundle
	store, tenants, err := purgeTenants()
	if err != nil {
		return out, purgeFailed(0, err)
	}
	// 恢复模式允许库比记录旧，但不追加新事件。
	ledger := data.NewRestoredLedger(store, data.InstalledPersonnelKeys())
	for _, tenant := range tenants {
		list, err := exportList(ctx, db, ledger, tenant)
		if err != nil {
			return out, purgeFailed(tenant, err)
		}
		out.Lists = append(out.Lists, list)
	}
	return out, nil
}

// exportList 先列出资料再取记录位置，签名后记录有变化就会被拒绝。
func exportList(ctx context.Context, db *localdb.Database, ledger *data.PurgeLedger, tenant int64) (recleanList, error) {
	proofs, err := ledger.RestoreProofs(ctx, db.Client, tenant)
	if err != nil {
		return recleanList{}, err
	}
	status, err := ledger.Status(ctx, db.Client, tenant)
	if err != nil {
		return recleanList{}, err
	}
	// 只取编号、随机号、类别和版本。
	out := recleanList{Tenant: tenant, Water: status.Water, No: status.No, Sum: status.Sum, Proofs: make([]recleanProof, 0, len(proofs))}
	for _, p := range proofs {
		key := p.Receipt.Key
		out.Proofs = append(out.Proofs, recleanProof{Tenant: key.Tenant, ID: key.ID, UID: key.UID, Item: key.Item, Epoch: key.Epoch, Through: p.Through,
			Prior: recleanRows(p.Prior), SealVersion: p.Seal.Version, SealRevoked: recleanRows(p.Seal.Revoked), ReceiptVersion: p.Receipt.Version})
	}
	// 不支持的代次和缺项在导出时就停下。
	if !out.valid() {
		return recleanList{}, errBundleFormat
	}
	return out, nil
}

// recleanRows 转为清单里的用途版本。
func recleanRows(rows []data.PurgeUse) []recleanUse {
	out := make([]recleanUse, len(rows))
	for i, row := range rows {
		out[i] = recleanUse{Tenant: row.Tenant, ID: row.ID, Version: row.Version}
	}
	return out
}

// valid 清单只含本企业资料，水位一致且不重复。
func (l recleanList) valid() bool {
	seen := map[int64]bool{}
	for _, p := range l.Proofs {
		if !validRecleanProof(p) || p.Tenant != l.Tenant || p.Through != l.Water || seen[p.ID] {
			return false
		}
		seen[p.ID] = true
	}
	return l.Tenant > 0 && l.Water >= 0 && l.No >= 0 && (l.No == 0 || l.Sum != "")
}

// writeBundle 只新建文件，写完落盘。已有同名文件时拒绝，避免拿错清单。
func writeBundle(path string, b recleanBundle) error {
	raw, err := json.Marshal(b)
	if err != nil || !filepath.IsAbs(path) {
		return purgeFailed(0, errBundleWrite)
	}
	// 名称已存在就失败，由人确认后再换名或删除。
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return purgeFailed(0, errBundleWrite)
	}
	_, err = f.Write(raw)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return purgeFailed(0, errBundleWrite)
	}
	return nil
}

// signReclean 由保管人在离线机器上执行。签名前应先看过待签清单。
func signReclean(env func(string) string) error {
	log.Print("【人事资料-离线签名】请求={}")
	// 有数据库配置说明是服务器，私钥不该出现在这里。
	if env("PLAT_DSN") != "" || env("PLAT_DB_TARGET") != "" {
		return purgeFailed(0, errSignOnline)
	}
	b, err := readDraft(env("PLAT_PER_RECOVERY_DRAFT"))
	if err != nil {
		return purgeFailed(0, err)
	}
	// 私钥只在签名期间留在内存。
	key, err := signPrivateKey(env("PLAT_PER_SIGN_PRIVATE_FILE"))
	defer clear(key)
	if err != nil {
		return purgeFailed(0, err)
	}
	raw, err := json.Marshal(b.Lists)
	if err != nil {
		return purgeFailed(0, errBundleFormat)
	}
	b.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))
	return writeBundle(env("PLAT_PER_RECOVERY_FILE"), b)
}

// readDraft 只接受没有签过、范围合规的待签清单。
func readDraft(path string) (recleanBundle, error) {
	var b recleanBundle
	body, err := recleanFileBody(path)
	if err != nil {
		return b, err
	}
	if json.Unmarshal(body, &b, json.RejectUnknownMembers(true)) != nil || b.Signature != "" || !b.valid() {
		return b, errBundleFormat
	}
	return b, nil
}

// signPrivateKey 读取标准 PKCS#8 格式的私钥，权限过宽时拒绝。
func signPrivateKey(path string) (ed25519.PrivateKey, error) {
	body, err := recleanFileBody(path)
	defer clear(body)
	if err != nil {
		return nil, errSignKey
	}
	// 其他算法和加了口令的私钥都不接受。
	block, _ := pem.Decode(body)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errSignKey
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errSignKey
	}
	return key, nil
}

// valid 至少一家企业，企业不重复。
func (b recleanBundle) valid() bool {
	seen := map[int64]bool{}
	for _, list := range b.Lists {
		if !list.valid() || seen[list.Tenant] {
			return false
		}
		seen[list.Tenant] = true
	}
	return len(b.Lists) > 0
}

// readRecleanBundle 验签后返回清单。原来的单件清单也接受，按一家企业一件处理。
func readRecleanBundle(path string, public ed25519.PublicKey) (recleanBundle, error) {
	body, err := recleanFileBody(path)
	if err != nil {
		return recleanBundle{}, err
	}
	// 两种格式的字段互不相同，不会混淆。
	var single recleanFile
	if json.Unmarshal(body, &single, json.RejectUnknownMembers(true)) == nil && single.Proof.ID > 0 {
		if _, err = readPersonnelRecleanProof(path, public); err != nil {
			return recleanBundle{}, err
		}
		p := single.Proof
		return recleanBundle{Lists: []recleanList{{Tenant: p.Tenant, Water: p.Through, Proofs: []recleanProof{p}}}}, nil
	}
	return openBundle(body, public)
}

// openBundle 签名覆盖全部清单，任何改动或错误公钥都拒绝。
func openBundle(body []byte, public ed25519.PublicKey) (recleanBundle, error) {
	var b recleanBundle
	if json.Unmarshal(body, &b, json.RejectUnknownMembers(true)) != nil || len(public) != ed25519.PublicKeySize {
		return recleanBundle{}, errBundleFormat
	}
	raw, err := json.Marshal(b.Lists)
	if err != nil {
		return recleanBundle{}, errBundleFormat
	}
	sig, err := decodeStrictKey(b.Signature, ed25519.SignatureSize)
	if err != nil || !ed25519.Verify(public, raw, sig) {
		return recleanBundle{}, errors.New("恢复清单签名无效")
	}
	// 签名有效后仍核对范围。没有行号的清单不能冒充最新。
	stray := slices.ContainsFunc(b.Lists, func(list recleanList) bool { return list.No == 0 })
	if stray || !b.valid() {
		return recleanBundle{}, errBundleFormat
	}
	return b, nil
}

// runRecleanBundle 逐家企业执行。中断后可以用同一份清单重来，已清除的直接跳过。
func runRecleanBundle(ctx context.Context, db *localdb.Database, runtime recleanRuntime, b recleanBundle) error {
	if runtime.ledger == nil {
		return errRecleanUnconfigured
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	for _, list := range b.Lists {
		if err := runRecleanList(ctx, db, runtime.withList(list), list); err != nil {
			return purgeFailed(list.Tenant, err)
		}
		log.Printf("PER_PURGE_RECLEANED tenant=%d count=%d", list.Tenant, len(list.Proofs))
	}
	return nil
}

// withList 每件清除前都重核一次：记录仍停在签名时的位置。
func (r recleanRuntime) withList(list recleanList) recleanRuntime {
	ledger := r.ledger
	r.Gate = func(ctx context.Context, db *localdb.Database) error {
		// 原单件清单没有行号，仍由水位核对。
		if list.No == 0 {
			return nil
		}
		return ledger.Verify(ctx, db.Client, list.Tenant, data.LedgerStatus{No: list.No, Sum: list.Sum})
	}
	return r
}

// runRecleanList 先逐件清除，再确认没有遗漏并收尾。
func runRecleanList(ctx context.Context, db *localdb.Database, runtime recleanRuntime, list recleanList) error {
	// 清单为空时也要过同样的门禁，才能作废未完成事件。
	if err := personnelRecleanGate(runtime.Env, ctx, db); err != nil {
		return err
	}
	if err := runtime.Gate(ctx, db); err != nil {
		return err
	}
	// 中途失败时已清除的保持已清除，其余仍由启动守卫拦住。
	for _, p := range list.Proofs {
		proof, err := recleanFile{Proof: p}.proof()
		if err != nil {
			return err
		}
		if err = runPersonnelRecoverProof(ctx, db, runtime, proof); err != nil {
			return err
		}
	}
	return runtime.ledger.FinishRestore(ctx, db.Client, list.Tenant)
}

// 恢复复清只在隔离库、写入已停、库外签名清单与连续进度均核实时执行。
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// errRecleanUnconfigured 没有可用的清除记录目录，无法核对最新进度。
var errRecleanUnconfigured = errors.New("恢复复清未接入库外副本与进度核验，拒绝执行")

// recleanUse 是清单中的原用途版本，字段只允许既有计期身份。
type recleanUse struct {
	Tenant  int64 `json:"tenant"`  // 企业
	ID      int64 `json:"id"`      // 用途行
	Version int64 `json:"version"` // 撤权前版号
}

// recleanProof 是独立签发方签署的恢复复清内容，不含公钥、路径或删除回调。
type recleanProof struct {
	Tenant         int64        `json:"tenant"`         // 企业
	ID             int64        `json:"id"`             // 资料行
	UID            string       `json:"uid"`            // 不变资料号
	Item           string       `json:"item"`           // 资料用途
	Epoch          int32        `json:"epoch"`          // 清除代次
	Through        int64        `json:"through"`        // 签发方声明的已核水位
	Prior          []recleanUse `json:"prior"`          // 封底前已撤用途
	SealVersion    int64        `json:"sealVersion"`    // 封闭后行版
	SealRevoked    []recleanUse `json:"sealRevoked"`    // 封底时撤用途
	ReceiptVersion int64        `json:"receiptVersion"` // 清除回执行版
}

// recleanFile 只承载签名清单和清单外签名，公钥只从部署环境读取。
type recleanFile struct {
	Proof     recleanProof `json:"proof"`     // 已签内容
	Signature string       `json:"signature"` // 对 proof JSON 的 Base64 Ed25519 签名
}

// recleanRuntime 是部署注入的库外连续副本、最新进度和隔离停写门禁。
type recleanRuntime struct {
	Journal data.PurgeJournal                              // 库外连续副本
	Gate    func(context.Context, *localdb.Database) error // 隔离库与停写核验
	Env     func(string) string                            // 本次命令的环境读取器
	ledger  *data.PurgeLedger                              // 正式清除记录，用于核对清单和收尾
}

// recoverPersonnelPurge 正式入口：未接入库外进度或缺少验签配置时拒绝执行。
func recoverPersonnelPurge(ctx context.Context, db *localdb.Database) error {
	log.Print("【人事资料-恢复复清】请求={}")
	if db == nil || db.Client == nil || !personnelWritesEnabled() {
		return errors.New("恢复复清未获本机写入资格")
	}
	// 先验部署公钥与私有签名清单，再要求正式接入运行时。
	public, err := recleanSignKey(os.Getenv)
	if err != nil {
		return err
	}
	bundle, err := readRecleanBundle(os.Getenv("PLAT_PER_RECOVERY_FILE"), public)
	if err != nil {
		return err
	}
	runtime, err := installedRecleanRuntime()
	if err != nil {
		return err
	}
	return runRecleanBundle(ctx, db, runtime.withEnv(os.Getenv), bundle)
}

// installedRecleanRuntime 没有设置清除记录目录时拒绝。停写门禁按每份清单另行装配。
func installedRecleanRuntime() (recleanRuntime, error) {
	store, err := openPurgeStore()
	if err != nil {
		return recleanRuntime{}, errors.Join(errRecleanUnconfigured, err)
	}
	ledger := data.NewRestoredLedger(store, data.InstalledPersonnelKeys())
	return recleanRuntime{Journal: ledger, ledger: ledger}, nil
}

// runPersonnelRecover 校验命令开关、部署公钥和签名文件后交给注入的受控运行时。
func runPersonnelRecover(ctx context.Context, db *localdb.Database, env func(string) string, runtime recleanRuntime) error {
	if db == nil || db.Client == nil || !personnelWritesEnabled() {
		return errors.New("恢复复清未获本机写入资格")
	}
	public, err := recleanSignKey(env)
	if err != nil {
		return err
	}
	proof, err := readPersonnelRecleanProof(env("PLAT_PER_RECOVERY_FILE"), public)
	if err != nil {
		return err
	}
	return runPersonnelRecoverProof(ctx, db, runtime.withEnv(env), proof)
}

// withEnv 只把本次命令的环境读取器附加到运行时，不改变部署实现。
func (r recleanRuntime) withEnv(env func(string) string) recleanRuntime {
	r.Env = env
	return r
}

// runPersonnelRecoverProof 只装配已验签清单，隔离门禁和进度核验由运行时完成。
func runPersonnelRecoverProof(ctx context.Context, db *localdb.Database, runtime recleanRuntime, proof data.RestoreProof) error {
	if runtime.Journal == nil || runtime.Gate == nil || runtime.Env == nil {
		return errRecleanUnconfigured
	}
	// 门禁在进入服务复清前由运行时重新核实。
	job := service.PersonnelReclean{DB: db.Client, Keys: data.InstalledPersonnelKeys(), At: time.Now().UTC(), Proof: proof, Journal: runtime.Journal,
		Gate: func(c context.Context) error {
			// 部署核准与数据库停写检查缺一不可，扩展门禁不能跳过基础检查。
			if err := personnelRecleanGate(runtime.Env, c, db); err != nil {
				return err
			}
			return runtime.Gate(c, db)
		}}
	return job.Run(ctx)
}

// personnelRecleanGate 隔离恢复库必须由部署声明且没有其他活动或未结束写入会话。
func personnelRecleanGate(env func(string) string, ctx context.Context, db *localdb.Database) error {
	if env == nil || env("PLAT_PER_RECOVERY_ISOLATED") != "1" || db == nil {
		return data.ErrPurgePending
	}
	if err := db.CheckRecoveryIsolation(ctx); err != nil {
		return errors.Join(data.ErrPurgePending, err)
	}
	return nil
}

// recleanSignKey 只从部署配置读取 Ed25519 公钥，缺失或格式错误拒绝。
func recleanSignKey(env func(string) string) (ed25519.PublicKey, error) {
	if env == nil {
		return nil, errors.New("缺少部署签发公钥")
	}
	raw, err := decodeStrictKey(env("PLAT_PER_SIGN_KEY"), ed25519.PublicKeySize)
	if err != nil {
		return nil, err
	}
	return ed25519.PublicKey(raw), nil
}

// decodeStrictKey 严格解码固定长度 Base64 公钥或签名，不接受未规范编码。
func decodeStrictKey(raw string, size int) ([]byte, error) {
	body, err := base64.StdEncoding.Strict().DecodeString(raw)
	if err != nil || len(body) != size {
		return nil, errors.New("部署签发公钥格式无效")
	}
	return body, nil
}

// readPersonnelRecleanProof 读取私有文件、拒绝未知字段并用部署公钥核对签名。
func readPersonnelRecleanProof(path string, public ed25519.PublicKey) (data.RestoreProof, error) {
	body, err := recleanFileBody(path)
	if err != nil {
		return data.RestoreProof{}, err
	}
	var file recleanFile
	if err = json.Unmarshal(body, &file, json.RejectUnknownMembers(true)); err != nil || len(public) != ed25519.PublicKeySize {
		return data.RestoreProof{}, errors.New("恢复清单格式无效")
	}
	if err = verifyRecleanProof(file, public); err != nil {
		return data.RestoreProof{}, err
	}
	return file.proof()
}

// verifyRecleanProof 签名覆盖原始 proof 结构，任何字段改动或错误公钥均拒绝。
func verifyRecleanProof(file recleanFile, public ed25519.PublicKey) error {
	raw, err := json.Marshal(file.Proof)
	if err != nil {
		return errors.New("恢复清单格式无效")
	}
	sig, err := decodeStrictKey(file.Signature, ed25519.SignatureSize)
	if err != nil || !ed25519.Verify(public, raw, sig) {
		return errors.New("恢复清单签名无效")
	}
	if !validRecleanProof(file.Proof) {
		return errors.New("恢复清单范围无效")
	}
	return nil
}

// validRecleanProof 拒绝缺项、错代次或版本不能对应的清单。
func validRecleanProof(p recleanProof) bool {
	if p.Tenant <= 0 || p.ID <= 0 || p.UID == "" || p.Item == "" || p.Epoch != 1 || p.Through <= 0 || p.SealVersion <= 1 || p.ReceiptVersion != p.SealVersion+1 {
		return false
	}
	return validRecleanUses(p.Tenant, p.Prior) && validRecleanUses(p.Tenant, p.SealRevoked)
}

// validRecleanUses 撤用清单必须属于同企业且定位有效。
func validRecleanUses(tenant int64, rows []recleanUse) bool {
	for _, row := range rows {
		if row.Tenant != tenant || row.ID <= 0 || row.Version <= 0 {
			return false
		}
	}
	return true
}

// recleanFileBody 限制清单位置、类型、权限和大小，读取期间复核文件身份。
func recleanFileBody(path string) ([]byte, error) {
	const limit = 1 << 20
	original, err := recleanRegular(path, limit)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return recleanRead(f, original, limit)
}

// recleanRegular 校验私有普通文件及大小上限。
func recleanRegular(path string, limit int64) (os.FileInfo, error) {
	if path == "" || !filepath.IsAbs(path) {
		return nil, errors.New("恢复清单路径无效")
	}
	original, err := os.Lstat(path)
	if err != nil || !original.Mode().IsRegular() || original.Mode().Perm()&0077 != 0 || original.Size() > limit {
		return nil, errors.New("恢复清单不是私有普通文件")
	}
	return original, nil
}

// recleanRead 读取期间复核文件身份并限制实际字节数。
func recleanRead(f *os.File, original os.FileInfo, limit int64) ([]byte, error) {
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, original) {
		return nil, errors.New("恢复清单读取期间发生变化")
	}
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, errors.New("恢复清单大小无效")
	}
	return body, nil
}

// proof 将已验签清单映射到既有 RestoreProof，不引入第二套事件结构。
func (in recleanFile) proof() (data.RestoreProof, error) {
	p := in.Proof
	key := per.PurgeKey{Tenant: p.Tenant, ID: p.ID, UID: p.UID, Item: p.Item, Epoch: p.Epoch}
	return data.RestoreProof{Through: p.Through, Prior: recleanUses(p.Prior),
		Seal:    data.PurgeEvent{Key: key, Version: p.SealVersion, Stage: "SEALED", Revoked: recleanUses(p.SealRevoked)},
		Receipt: data.PurgeEvent{Key: key, Version: p.ReceiptVersion, Stage: "PURGED"}}, nil
}

// recleanUses 批量转换原用途版本，保持既有判定层的字段含义。
func recleanUses(rows []recleanUse) []data.PurgeUse {
	out := make([]data.PurgeUse, len(rows))
	for i, row := range rows {
		out[i] = data.PurgeUse{Tenant: row.Tenant, ID: row.ID, Version: row.Version}
	}
	return out
}

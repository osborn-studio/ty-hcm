// 恢复复清仅在显式本机命令、真实写入开关和私有连续清单齐备时执行。
package main

import (
	"context"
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

// recleanUse 是清单中的原用途版本，字段只允许既有计期身份。
type recleanUse struct {
	Tenant  int64 `json:"tenant"`  // 企业
	ID      int64 `json:"id"`      // 用途行
	Version int64 `json:"version"` // 撤权前版号
}

// recleanFile 只承载 PurgeRecovery 所需的清单，不接受对象路径或删除回调。
type recleanFile struct {
	Tenant         int64        `json:"tenant"`         // 企业
	ID             int64        `json:"id"`             // 资料行
	UID            string       `json:"uid"`            // 不变资料号
	Item           string       `json:"item"`           // 资料用途
	Epoch          int32        `json:"epoch"`          // 清除代次
	Isolated       bool         `json:"isolated"`       // 隔离证明
	Through        int64        `json:"through"`        // 本次已核水位
	Latest         int64        `json:"latest"`         // 最新可信水位
	Prior          []recleanUse `json:"prior"`          // 封底前已撤用途
	SealVersion    int64        `json:"sealVersion"`    // 封闭后行版
	SealRevoked    []recleanUse `json:"sealRevoked"`    // 封底时撤用途
	ReceiptVersion int64        `json:"receiptVersion"` // 清除回执行版
}

// recoverPersonnelPurge 复用现有恢复复清服务，不启动 HTTP、调度或外部发送。
func recoverPersonnelPurge(ctx context.Context, db *localdb.Database) error {
	log.Print("【人事资料-恢复复清】请求={}")
	if db == nil || db.Client == nil || !personnelWritesEnabled() {
		return errors.New("恢复复清未获本机写入资格")
	}
	proof, err := readPersonnelRecleanProof(os.Getenv("PLAT_PER_RECOVERY_FILE"))
	if err != nil {
		return err
	}
	job := service.PersonnelReclean{DB: db.Client, Keys: data.InstalledPersonnelKeys(), At: time.Now().UTC(), Proof: proof}
	return job.Run(ctx)
}

// readPersonnelRecleanProof 读取普通私有文件并拒绝未知字段。
func readPersonnelRecleanProof(path string) (data.RestoreProof, error) {
	body, err := recleanFileBody(path)
	if err != nil {
		return data.RestoreProof{}, err
	}
	var in recleanFile
	if err = json.Unmarshal(body, &in, json.RejectUnknownMembers(true)); err != nil {
		return data.RestoreProof{}, errors.New("恢复清单格式无效")
	}
	return in.proof(), nil
}

// recleanFileBody 限制清单位置、类型、权限和大小，读取期间复核文件身份。
func recleanFileBody(path string) ([]byte, error) {
	const limit = 1 << 20
	if path == "" || !filepath.IsAbs(path) {
		return nil, errors.New("恢复清单路径无效")
	}
	original, err := os.Lstat(path)
	if err != nil || !original.Mode().IsRegular() || original.Mode().Perm()&0077 != 0 || original.Size() > limit {
		return nil, errors.New("恢复清单不是私有普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	// 打开后复核描述符，防止路径在检查后被替换。
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, original) {
		return nil, errors.New("恢复清单读取期间发生变化")
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// proof 将磁盘清单映射到现有 RestoreProof，不引入另一套事件结构。
func (in recleanFile) proof() data.RestoreProof {
	key := per.PurgeKey{Tenant: in.Tenant, ID: in.ID, UID: in.UID, Item: in.Item, Epoch: in.Epoch}
	return data.RestoreProof{Isolated: in.Isolated, Through: in.Through, Latest: in.Latest, Prior: recleanUses(in.Prior),
		Seal:    data.PurgeEvent{Key: key, Version: in.SealVersion, Stage: "SEALED", Revoked: recleanUses(in.SealRevoked)},
		Receipt: data.PurgeEvent{Key: key, Version: in.ReceiptVersion, Stage: "PURGED"}}
}

// recleanUses 批量转换原用途版本，保持既有判定层的字段含义。
func recleanUses(rows []recleanUse) []data.PurgeUse {
	out := make([]data.PurgeUse, len(rows))
	for i, row := range rows {
		out[i] = data.PurgeUse{Tenant: row.Tenant, ID: row.ID, Version: row.Version}
	}
	return out
}

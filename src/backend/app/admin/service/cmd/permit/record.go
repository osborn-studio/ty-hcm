// 清单和演练结果是两份独立的 JSON 文件，由人从部署机和演练机带到签发机。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"time"
)

// 两种记录各有固定的种类名，防止文件拿反。
const (
	kindInventory = "inventory"
	kindRehearsal = "rehearsal"
	maxRecord     = 64 << 10 // 单个文件最多 64 KiB
)

var errRecord = errors.New("清单或演练结果不是本命令输出的原文件")

// manifest 是部署机上目标库的只读清单，不含口令和连接串。
type manifest struct {
	Kind        string    `json:"kind"`          // 固定为 inventory
	Database    string    `json:"database"`      // 库名
	Schema      string    `json:"schema"`        // 安装模式
	Installer   string    `json:"installer"`     // 安装账号
	Mark        string    `json:"mark"`          // 库内环境标记
	Server      int       `json:"serverVersion"` // 数据库版本号
	Retired     []string  `json:"retired"`       // 已核对的停用账号
	Stage       string    `json:"stage"`         // 当前装到哪一步
	Fingerprint string    `json:"fingerprint"`   // 当前结构指纹
	Tenants     int       `json:"tenants"`       // 已有企业数
	Target      string    `json:"target"`        // 部署机上的程序所登记的最终结构
	TakenAt     time.Time `json:"takenAt"`       // 清点时间
}

// rehearsal 是隔离演练的结果，指纹都是实测值。
type rehearsal struct {
	Kind      string    `json:"kind"`          // 固定为 rehearsal
	Server    int       `json:"serverVersion"` // 演练库版本号
	Empty     string    `json:"empty"`         // 空模式的指纹
	Created   string    `json:"created"`       // 建表后、补充约束前的指纹
	Installed string    `json:"installed"`     // 第一步完成后的指纹
	Guarded   string    `json:"guarded"`       // 第二步完成后的指纹
	TakenAt   time.Time `json:"takenAt"`       // 演练时间
}

// plainName 限定库内名称的写法。清单来自别的机器，不能让控制字符改写终端显示。
var plainName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// validNames 至少要有一个名称，并且每个都合规。
func validNames(names []string) bool {
	return len(names) > 0 && !slices.ContainsFunc(names, func(name string) bool { return !plainName.MatchString(name) })
}

// readRecord 只接受一份完整的记录，拒绝多余字段、拼接内容和过大的文件。
func readRecord(path string, record any) error {
	f, err := os.Open(path)
	if err != nil {
		return errRecord
	}
	// 只读文件，关闭失败不影响内容。
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxRecord+1))
	if err != nil || len(raw) > maxRecord {
		return errRecord
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(record) != nil || d.Decode(new(any)) != io.EOF {
		return errRecord
	}
	return nil
}

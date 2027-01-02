// Package purgelog 保存清除事件的库外连续记录。只追加，写完落盘才算数，任何残缺都停下。
// 本包不连数据库，不认识人员资料，只处理编号、版本和校验链。
package purgelog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"regexp"
	"time"
)

// 固定错误不带路径和内容，调用方可以直接写日志。
var (
	ErrPrivate = errors.New("清除记录目录或文件不可用，或权限过宽")
	ErrAbsent  = errors.New("清除记录还没有启用")
	ErrExists  = errors.New("清除记录已经启用")
	ErrLost    = errors.New("清除记录文件丢失，或尾部内容丢失")
	ErrTorn    = errors.New("清除记录末尾有半条，须由人核对后修复")
	ErrBroken  = errors.New("清除记录被改动或缺号")
	ErrBusy    = errors.New("清除记录正由另一方使用")
	ErrEvent   = errors.New("清除事件不合规或水位不连续")
	ErrWrite   = errors.New("清除记录写入失败")
)

// 行的五种用途。
const (
	kindOpen  = "OPEN"  // 首次启用
	kindEvent = "EVENT" // 清除事件，写入时未定
	kindKeep  = "KEEP"  // 前面未定的事件已随数据库提交
	kindVoid  = "VOID"  // 前面未定的事件已随数据库回滚
	kindUndo  = "UNDO"  // 恢复旧库后作废没有清完的事件
)

// stages 只接受清除链使用的固定阶段。
var stages = map[string]bool{"CLOSED": true, "MIXED": true, "SEALED": true, "DELETING": true, "PURGED": true, "REFUSED": true}

// 文字字段只能是代码，姓名和说明写不进来。
var (
	uidText  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	itemText = regexp.MustCompile(`^[A-Z_]{1,24}$`)
)

// Use 一份被撤回的用途及撤回前版本。
type Use struct {
	ID      int64 `json:"id"`      // 用途编号
	Version int64 `json:"version"` // 撤回前版本
}

// Event 一批清除事件，只含编号和版本。
type Event struct {
	ID      int64  `json:"id"`               // 资料编号
	UID     string `json:"uid"`              // 不变随机号
	Item    string `json:"item"`             // 资料类别代码
	Epoch   int32  `json:"epoch"`            // 清除代次
	Version int64  `json:"version"`          // 资料行版
	Stage   string `json:"stage"`            // 阶段
	Part    int    `json:"part"`             // 批序
	Total   int    `json:"total"`            // 总批数
	Through int64  `json:"through"`          // 水位
	Revoked []Use  `json:"revoked,omitzero"` // 本批撤回的用途
}

// valid 缺项、越界或含非代码文字时拒绝落盘。
func (e Event) valid() bool {
	if e.ID <= 0 || e.Epoch < 0 || e.Version <= 0 || e.Part < 1 || e.Total < e.Part || e.Through <= 1 {
		return false
	}
	if !stages[e.Stage] || !uidText.MatchString(e.UID) || !itemText.MatchString(e.Item) {
		return false
	}
	for _, u := range e.Revoked {
		if u.ID <= 0 || u.Version <= 0 {
			return false
		}
	}
	return true
}

// line 文件中的一行。校验值覆盖本行其余全部内容和前一行的校验值。
type line struct {
	No     int64     `json:"no"`              // 行号，从一开始连续
	Kind   string    `json:"kind"`            // 行用途
	At     time.Time `json:"at"`              // 写入时刻，只供人查看
	Tenant int64     `json:"tenant"`          // 企业
	Mark   string    `json:"mark,omitzero"`   // 本份记录的编号，只在首行
	Event  *Event    `json:"event,omitzero"`  // 清除事件
	Waters []int64   `json:"waters,omitzero"` // 作废的水位
	Prev   string    `json:"prev"`            // 前一行校验值
	Sum    string    `json:"sum"`             // 本行校验值
}

// seal 计算校验值并编码为带换行的一行。
func (l line) seal() ([]byte, string, error) {
	l.Sum = ""
	body, err := json.Marshal(l)
	if err != nil {
		return nil, "", ErrEvent
	}
	digest := sha256.Sum256(body)
	l.Sum = hex.EncodeToString(digest[:])
	// 带上校验值再编码一次，写入的就是这份字节。
	body, err = json.Marshal(l)
	if err != nil {
		return nil, "", ErrEvent
	}
	return append(body, '\n'), l.Sum, nil
}

// parse 重新编码后须与原字节完全相同，空格、次序或未知字段的变化都算改动。
func parse(raw []byte) (line, error) {
	var l line
	if json.Unmarshal(raw, &l, json.RejectUnknownMembers(true)) != nil {
		return line{}, ErrBroken
	}
	body, sum, err := l.seal()
	if err != nil || sum != l.Sum || !bytes.Equal(body, raw) {
		return line{}, ErrBroken
	}
	return l, nil
}

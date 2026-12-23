// 人事导出限流只使用私有材料根下的独立时间戳文件。
package perstore

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"time"
)

// exportQuotaPrefix 固定隔离限流文件与正式业务材料。
const exportQuotaPrefix = "per-export-quota-"

// exportQuotaMaximum 单份文件最多保留六十个近期时刻。
const exportQuotaMaximum = 60

// exportQuotaBytes 限制损坏文件读取，正常时间戳数组远低于此值。
const exportQuotaBytes = 4096

// exportQuota 一次限流核验所需的完整参数。
type exportQuota struct {
	key    string        // 企业、账号和账套的不可逆稳定摘要
	now    time.Time     // 企业排他锁内读取的数据库时刻
	window time.Duration // 滚动窗口长度
	limit  int           // 窗口内允许的最大次数
}

// ReserveExport 登记一次导出预览；正等待时长表示额度已经用尽。
func ReserveExport(key string, now time.Time, window time.Duration, limit int) (wait time.Duration, err error) {
	q := exportQuota{key: key, now: now, window: window, limit: limit}
	if err = validExportQuota(q); err != nil {
		return 0, err
	}
	root, err := materialRoot()
	if err != nil {
		return 0, err
	}
	// 根目录关闭失败也必须拒绝，不能默许未知存储状态。
	defer func() { err = errors.Join(err, root.Close()) }()
	return reserveExport(root, q)
}

// validExportQuota 校验摘要形式、窗口和次数，避免形成不受控文件名。
func validExportQuota(q exportQuota) error {
	decoded, err := hex.DecodeString(q.key)
	if err != nil || len(decoded) != 32 || q.now.IsZero() || q.window <= 0 || q.limit < 1 || q.limit > exportQuotaMaximum {
		return errors.New("人事导出限流参数无效")
	}
	return nil
}

// reserveExport 在企业排他锁内读取、裁剪并登记当前数据库时刻。
func reserveExport(root *os.Root, q exportQuota) (time.Duration, error) {
	marks, err := readExportQuota(root, q.key)
	if err != nil {
		return 0, err
	}
	marks, err = activeExportMarks(marks, q.now, q.window)
	if err != nil {
		return 0, err
	}
	// 满额时不写文件，以窗口内最早时刻计算正等待时长。
	if len(marks) >= q.limit {
		return marks[0].Add(q.window).Sub(q.now), nil
	}
	return 0, writeExportQuota(root, q.key, append(marks, q.now))
}

// readExportQuota 缺失的单个限流文件视为首次使用，其他读取失败均拒绝。
func readExportQuota(root *os.Root, key string) ([]time.Time, error) {
	f, err := root.Open(exportQuotaPrefix + key)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	marks, readErr := decodeExportQuota(f)
	return marks, errors.Join(readErr, f.Close())
}

// decodeExportQuota 只接受有限长度且至多六十项的时间戳数组。
func decodeExportQuota(r io.Reader) ([]time.Time, error) {
	raw, err := io.ReadAll(io.LimitReader(r, exportQuotaBytes+1))
	if err != nil || len(raw) > exportQuotaBytes {
		return nil, errors.New("人事导出限流文件读取失败")
	}
	var stamps []int64
	if json.Unmarshal(raw, &stamps) != nil || stamps == nil || len(stamps) > exportQuotaMaximum {
		return nil, errors.New("人事导出限流文件损坏")
	}
	return exportMarkTimes(stamps)
}

// exportMarkTimes 转换纳秒时间戳并拒绝无法属于有效窗口的非正值。
func exportMarkTimes(stamps []int64) ([]time.Time, error) {
	marks := make([]time.Time, len(stamps))
	for i, stamp := range stamps {
		if stamp <= 0 {
			return nil, errors.New("人事导出限流时刻无效")
		}
		marks[i] = time.Unix(0, stamp).UTC()
	}
	return marks, nil
}

// activeExportMarks 剔除窗口边界外的时刻，并按最早重试时刻排序。
func activeExportMarks(marks []time.Time, now time.Time, window time.Duration) ([]time.Time, error) {
	active := make([]time.Time, 0, len(marks))
	for _, mark := range marks {
		if mark.After(now) {
			return nil, errors.New("人事导出限流时刻晚于数据库时钟")
		}
		if mark.After(now.Add(-window)) {
			active = append(active, mark)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Before(active[j]) })
	return active, nil
}

// writeExportQuota 先把正文完整写入同目录随机临时文件，再原子替换正式文件，失败时清理。
func writeExportQuota(root *os.Root, key string, marks []time.Time) (err error) {
	raw, err := json.Marshal(exportMarkStamps(marks))
	if err != nil {
		return err
	}
	// 临时文件独占创建后，正文未完整落盘或替换失败都删除本次临时文件。
	temp, err := stageExportQuota(root, raw)
	if err != nil {
		return err
	}
	// 同目录重命名原子替换正式文件；跨进程和重启后仍以该文件为准。
	if err = root.Rename(temp, exportQuotaPrefix+key); err != nil {
		return errors.Join(err, root.Remove(temp))
	}
	return nil
}

// exportMarkStamps 文件正文只保留时刻，不保存人员、会话或查询内容。
func exportMarkStamps(marks []time.Time) []int64 {
	stamps := make([]int64, len(marks))
	for i, mark := range marks {
		stamps[i] = mark.UnixNano()
	}
	return stamps
}

// stageExportQuota 按零六零权限独占创建随机命名的同目录临时文件，写入、同步并关闭后给出相对根的文件名；失败时删除。
func stageExportQuota(root *os.Root, raw []byte) (temp string, err error) {
	// 临时文件名只含固定前缀和随机串，不来自稳定键，也不复用任何已有文件。
	temp = exportQuotaPrefix + "tmp-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	// 独占创建成功后，未完整落盘的临时文件一律删除。
	if err = flushExportQuota(f, raw); err != nil {
		return "", errors.Join(err, root.Remove(temp))
	}
	return temp, nil
}

// flushExportQuota 临时文件按零六零权限创建，写入后同步并关闭。
func flushExportQuota(f *os.File, raw []byte) error {
	_, err := f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

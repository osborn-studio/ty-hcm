// 逐日交接按实际所在地拆自然日，持久明细不随单号、人员别名或更正次数改变。
package perstore

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FollowupSource 由锁内原报到，或带独立工作前缀的正式来源还原。
type FollowupSource struct {
	TenantID int64  // 企业
	Episode  string // 首次报到或非报到工作稳定键
	Kind     string // 事项种类
	Origin   string // 首次真实来源行
}

// ItemKey 字段之间使用业务标识禁止的控制符，避免不同组合生成相同输入。
func (s FollowupSource) ItemKey() (string, error) {
	if s.TenantID < 1 || !keys(s.Episode, s.Kind) || !FollowupRef(s.Origin) {
		return "", roles.ErrInvalid
	}
	value := fmt.Sprintf("%d\x00%s\x00%s\x00%s", s.TenantID, s.Episode, s.Kind, s.Origin)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value))), nil
}

// FollowupKeys 只接受逐日版本的持久行号。旧月件继续按原清单行号核验。
func FollowupKeys(id int64) (string, string, error) {
	if id <= 0 {
		return "", "", roles.ErrInvalid
	}
	n := strconv.FormatInt(id, 10)
	return "FR7." + n, "PF7." + n, nil
}

// FollowupRef 保留受控引用的前零和原文，拒绝超限或控制字符。
func FollowupRef(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && utf8.RuneCountInString(value) <= 128 && strings.IndexFunc(value, unicode.IsControl) < 0
}

// FollowupDay 仅日期列使用 UTC 零点传输当地年月日，不把日期当作实际报到时刻。
type FollowupDay struct {
	Item   string     // 稳定明细键
	Period string     // 持久期间键
	From   *time.Time // 当地日
	Until  *time.Time // 次日
}

// Days 无日期事项只建一项，期间必须有明确的核实范围。
func (s FollowupSource) Days(span orgfacts.Period, zone string) ([]FollowupDay, error) {
	item, err := s.ItemKey()
	if err != nil {
		return nil, err
	}
	if span == (orgfacts.Period{}) {
		return []FollowupDay{{Item: item, Period: "NONE"}}, nil
	}
	// 校验真实的当地零点及边界，逐日推进而非加固定时长。
	from, until, err := per.PeriodBounds(span, zone)
	if err != nil {
		return nil, err
	}
	return splitFollowup(item, from, until)
}

// ErrFollowupSpan 在逐日分配内存前拒绝过大的日期范围。
var ErrFollowupSpan = errors.New("单次最多登记 366 天，请分段登记")

// splitFollowup 跨夏令时也不能漏日或把缺失零点归到前一天。
func splitFollowup(item string, from, until time.Time) ([]FollowupDay, error) {
	var days []FollowupDay
	first := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(until.Year(), until.Month(), until.Day(), 0, 0, 0, 0, time.UTC)
	// 以自然日比较，跨夏令时或闰日不能按小时取整。
	if end.After(first.AddDate(0, 0, 366)) {
		return nil, ErrFollowupSpan
	}
	for d := first; d.Before(end); d = d.AddDate(0, 0, 1) {
		// 按每一片的当地日回查，拒绝发生过整日跳变的时区。
		local := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, from.Location())
		if local.Format(time.DateTime) != d.Format(time.DateTime) {
			return nil, roles.ErrInvalid
		}
		next := d.AddDate(0, 0, 1)
		days = append(days, FollowupDay{Item: item, Period: d.Format("D20060102"), From: &d, Until: &next})
	}
	return days, nil
}

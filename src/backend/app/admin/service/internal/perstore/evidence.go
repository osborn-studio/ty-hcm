// 核准行允许经独立核验的匹配标识，不接收明文证件或附件。
package perstore

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"time"

	// 共用平台的事务和身份模型。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// evidence 对外部编号保留原始格式。观察日仅用于旧号归属。
type evidence struct {
	Name            string `json:"name"`            // 核准姓名
	External        string `json:"external"`        // 外部永久键
	Verified        string `json:"verified"`        // 受控匹配标识
	DocumentType    string `json:"documentType"`    // 核验域
	PersonNo        string `json:"personNo"`        // 已有永久号
	StaffNo         string `json:"staffNo"`         // 旧工号
	OriginalCompany string `json:"originalCompany"` // 旧号原公司
	Observed        string `json:"observed"`        // 观察日
}

// digestText 限制匹配标识和来源对象名为完整摘要。
var digestText = regexp.MustCompile("^[0-9a-f]{64}$")

// loadEvidence 在读取文件前先检查独立匹配规则。
func (s sourceSnapshot) loadEvidence(ctx context.Context, db *ent.Client) (sourceSnapshot, error) {
	a := s.scope
	if !keys(a.Owner, a.Company, a.Domain, a.Match, a.Number, a.Store) || !traceText.MatchString(a.Tracking) || !digestText.MatchString(a.FileDigest) {
		return s, roles.ErrConflict
	}
	p, err := s.policy(ctx, db, "MATCH", a.Match)
	if err != nil {
		return s, err
	}
	// 核准企业和来源系统不得跨域复用匹配标识。
	var rule matching
	if decode(p.Spec, &rule) != nil || rule.Domain != a.Domain || rule.Company != a.Company {
		return s, roles.ErrConflict
	}
	return s.readApproved(rule)
}

// readApproved 校验文件身份后才能解析来源。
func (s sourceSnapshot) readApproved(rule matching) (sourceSnapshot, error) {
	body, err := readFile(s.scope.FileDigest)
	if err != nil {
		return s, err
	}
	if decode(body, &s.row) != nil || !s.row.valid(rule) {
		return s, roles.ErrConflict
	}
	return s, nil
}

// readFile 仅按核准摘要从受限根目录读取小型证据，不记录路径或原文。
func readFile(sum string) ([]byte, error) {
	dir := os.Getenv("PLAT_PER_SOURCE_DIR")
	if dir == "" {
		return nil, errors.New("人员来源未配置")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	return readEvidenceFile(root, sum)
}

// readEvidenceFile 单个来源最多十六千字节。
func readEvidenceFile(root *os.Root, sum string) ([]byte, error) {
	// 相对路径只能指向该摘要的单个文件。
	f, err := root.Open(sum + ".json")
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(f.Close)
	data, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(data) > 16384 || digest(data) != sum {
		return nil, errors.New("核准来源大小或摘要异常")
	}
	return data, nil
}

// valid 旧工号须同时具备原公司和明确日期。
func (e evidence) valid(r matching) bool {
	if !keys(e.Name, e.External, e.DocumentType) || e.DocumentType != r.VerifiedType || !digestText.MatchString(e.Verified) {
		return false
	}
	if e.PersonNo != "" && !keys(e.PersonNo) {
		return false
	}
	// 旧号三项均缺失表示不使用历史工号。
	if e.StaffNo == "" && e.OriginalCompany == "" && e.Observed == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, e.Observed)
	return err == nil && e.Observed >= "0001-01-01" && keys(e.StaffNo, e.OriginalCompany)
}

// keys 编号必须已按核准口径映射，不能擅自截断。
func keys(values ...string) bool {
	for _, v := range values {
		k, err := per.BusinessKey(v)
		if err != nil || k != v {
			return false
		}
	}
	return true
}

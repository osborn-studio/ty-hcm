// 平台受控文件与前端请求隔离，批准范围不能靠账号或在职数量推断。
package grantbasis

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"google.golang.org/protobuf/proto"
)

// Evidence 只保存核准件引用和明确列举的工作，独立管理不得借缺失的工作推断。
type Evidence struct {
	Proof       string  `json:"proof"`                 // 批准件引用，不保存说明原文
	Jobs        []int64 `json:"jobs,omitempty"`        // 正面列明的雇佣号
	Independent bool    `json:"independent,omitempty"` // 核准件明确授予独立资格
}

// Approval 将受控原件限定到一个账套、一个目标自然人和一次精确的办理意图。
type Approval struct {
	Tenant int64  `json:"tenant"` // 企业
	Book   int64  `json:"book"`   // 原授权账套
	Person string `json:"person"` // 受让人核准键
	Kind   string `json:"kind"`   // 原表类别
	Intent string `json:"intent"` // 原办理请求摘要
	Evidence
}

// Intent 对平台已解析的完整原件取摘要，保留请求号、版本、范围与预约时刻。
func Intent(in proto.Message) string {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(in)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// proofKey 文件和双人补核均只受理稳定的核准引用。
var proofKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/-]{0,127}$`)

// Valid 重复、空号、同时宣称两种来源均不能代替明确批准。
func (v Evidence) Valid() bool {
	if !proofKey.MatchString(v.Proof) || v.Independent == (len(v.Jobs) > 0) {
		return false
	}
	seen := make(map[int64]bool)
	for _, id := range v.Jobs {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// approvals 未配置时只表示缺证，损坏的核准文件不能部分采用。
func approvals() (map[string]Approval, error) {
	path := os.Getenv("PLAT_GRANT_BASIS_FILE")
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrSource
	}
	defer cleanup.Finish(file.Close)
	// 限制受控文件大小，避免在企业锁内无界读取。
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) > limit || !scopecatalog.ValidDocument(raw) {
		return nil, ErrSource
	}
	return decodeApprovals(raw)
}

// decodeApprovals 同一个意图只接受一份明确的核准清单。
func decodeApprovals(raw []byte) (map[string]Approval, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var rows []Approval
	if decoder.Decode(&rows) != nil || rows == nil {
		return nil, ErrSource
	}
	out := make(map[string]Approval, len(rows))
	// 不通过前缀、名称或模糊查询匹配授权。
	for _, v := range rows {
		if !v.complete() || out[v.Intent].Intent != "" {
			return nil, ErrSource
		}
		out[v.Intent] = v
	}
	return out, nil
}

// complete 委托批准由专用内部入口接收，文件不得改写委托双方。
func (v Approval) complete() bool {
	return v.Tenant > 0 && v.Book > 0 && strings.TrimSpace(v.Person) != "" && len(v.Intent) == 64 &&
		(v.Kind == Assignment || v.Kind == Direct) && v.Valid()
}

package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// workFile 仅处理隔离验收材料。编号与内容来自核准源，文件路径不经客户端传入。
type workFile struct {
	ID       uint32 `json:"id"`       // 受控文件编号
	Tenant   uint32 `json:"tenant"`   // 本企业
	Book     int64  `json:"book"`     // 原账套
	Object   string `json:"object"`   // 单一组织范围
	Business string `json:"business"` // 固定事项
	Version  string `json:"version"`  // 不可变版本
	Title    string `json:"title"`    // 材料名
	Text     string `json:"text"`     // 隔离样本正文
}

// loadFiles 目录缺省为空，格式损坏或重复编号时不允许取用。
func (x *workSession) loadFiles() error {
	path := os.Getenv("PLAT_FLOW_SOURCE_FILE")
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return ErrConflict
	}
	defer cleanup.Finish(f.Close)
	r := &io.LimitedReader{R: f, N: 8 << 20}
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var files []workFile
	if dec.Decode(&files) != nil || dec.Decode(new(any)) != io.EOF || r.N <= 0 {
		return ErrConflict
	}
	return x.indexFiles(files)
}

// valid 限制单件大小及版本格式。
func (v workFile) valid() bool {
	return v.ID > 0 && validKey(v.Version) && len(v.Version) <= 64 && orgText(v.Title) && validKey(v.Object) &&
		(v.Business == "CREATE" || structural(v.Business) || v.Business == "UPDATE") && len(v.Text) > 0 && len(v.Text) <= 1<<20 && utf8.ValidString(v.Text) && !strings.ContainsRune(v.Text, 0)
}

// material 附件不跨组织、版本或事项复用。
func (t *ticket) material() (workFile, bool) {
	v, ok := t.files[t.Form.EvidenceId]
	return v, ok && v.Object == t.Form.ObjectId && v.Business == t.Form.Business && t.Evidence == orgDigest(v)
}

// indexFiles 在当前账套建立核准材料索引。
func (x *workSession) indexFiles(files []workFile) error {
	x.files = map[string]workFile{}
	for _, v := range files {
		if v.Tenant != x.Actor.TenantID || v.Book != x.Actor.BookID {
			continue
		}
		key := fmt.Sprint(v.ID)
		if !v.valid() || x.files[key].ID != 0 {
			return ErrConflict
		}
		x.files[key] = v
	}
	return nil
}

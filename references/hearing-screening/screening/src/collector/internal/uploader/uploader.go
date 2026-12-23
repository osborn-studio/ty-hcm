// Package uploader 设备文件上传客户端：按上传契约以 multipart 提交文件与元数据。
package uploader

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Result 服务端上传响应（顶层字段直接解码，无 code/data 包壳）
type Result struct {
	FileID     uint32 `json:"fileId"`     // 服务端记录 ID
	Duplicated bool   `json:"duplicated"` // true 表示服务端已有同哈希，视为成功
}

// Uploader 上传客户端
type Uploader struct {
	baseURL string       // 服务端基地址（不带尾斜杠）
	apiKey  string       // 设备 API Key
	hc      *http.Client // 带超时的 HTTP 客户端
}

// New 创建上传客户端
func New(baseURL, apiKey string, timeout time.Duration) *Uploader {
	return &Uploader{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		hc:      &http.Client{Timeout: timeout},
	}
}

// Upload 以 multipart 方式上传单个文件。文件体量有 50MB 上限，直接读入内存组包。
func (u *Uploader) Upload(ctx context.Context, filePath, fileHash string, modTime time.Time) (*Result, error) {
	// 读取文件内容（≤50MB，内存组包）
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败: %w", err)
	}

	// 组装 multipart 表单：fileName/fileHash/fileModifiedAt + file
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	_ = mw.WriteField("fileName", filepath.Base(filePath))
	_ = mw.WriteField("fileHash", fileHash)
	_ = mw.WriteField("fileModifiedAt", modTime.Format(time.RFC3339))
	fw, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return nil, err
	}
	if _, err = fw.Write(data); err != nil {
		return nil, err
	}
	if err = mw.Close(); err != nil {
		return nil, err
	}

	// 构造请求：X-Device-Api-Key 鉴权头
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.baseURL+"/device/v1/files/upload", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Device-Api-Key", u.apiKey)

	// 发送请求
	resp, err := u.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("上传请求失败: %w", err)
	}
	defer resp.Body.Close()

	// 读取响应体（限 1MB 防异常大响应）并按状态码裁决
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("上传失败 HTTP %d: %s", resp.StatusCode, string(respBody))
	}
	// 解码业务响应
	res := &Result{}
	if err := json.Unmarshal(respBody, res); err != nil {
		return nil, fmt.Errorf("解析上传响应失败: %w", err)
	}
	return res, nil
}

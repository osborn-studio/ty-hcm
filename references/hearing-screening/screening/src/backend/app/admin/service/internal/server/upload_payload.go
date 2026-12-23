package server

// withSanitizedUploadPayload 在业务调用结束后清空上传字节，避免通用日志中间件序列化原始文件。
func withSanitizedUploadPayload[T any](payload *[]byte, call func() (T, error)) (T, error) {
	defer sanitizeUploadPayload(payload)
	return call()
}

// sanitizeUploadPayload 擦除上传缓冲区并释放请求对象对原始内容的引用。
func sanitizeUploadPayload(payload *[]byte) {
	if payload == nil {
		return
	}
	clear(*payload)
	*payload = nil
}

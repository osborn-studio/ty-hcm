package testkit

// Memory 放在内存里的登录信息，代替真正的钥匙串。
type Memory struct {
	Data   []byte // 当前内容
	Broken error  // 不为空时，读和存都失败
}

// Load 读出。
func (m *Memory) Load() ([]byte, error) {
	return m.Data, m.Broken
}

// Save 覆盖保存。
func (m *Memory) Save(data []byte) error {
	if m.Broken == nil {
		m.Data = append([]byte(nil), data...)
	}
	return m.Broken
}

// Clear 清除，损坏时也能清。
func (m *Memory) Clear() error {
	m.Data, m.Broken = nil, nil
	return nil
}

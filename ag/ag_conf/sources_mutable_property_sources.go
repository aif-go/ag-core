package ag_conf

import (
	"github.com/aif-go/ag-core/ag/ag_ext"
	"fmt"
	"sync"
)

// MutablePropertySources 可变的属性源集合实现
type MutablePropertySources struct {
	lock               sync.RWMutex // 读写锁保护并发访问
	propertySourceList *ag_ext.CopyOnWriteSlice[IPropertySource]
}

func NewMutablePropertySources() *MutablePropertySources {
	return &MutablePropertySources{
		lock:               sync.RWMutex{},
		propertySourceList: ag_ext.NewCopyOnWriteSlice[IPropertySource](),
	}
}

/* ========= 实现IPropertySources接口 ======== */

// Get 获取指定名称的属性源，不存在时返回nil
func (m *MutablePropertySources) Get(name string) IPropertySource {
	m.lock.RLock()
	defer m.lock.RUnlock()

	pslist := m.propertySourceList.Value()
	for _, ps := range pslist {
		// if ps.GetName() == name {
		if ps.EqualsName(name) {
			return ps
		}
	}
	return nil
}

func (m *MutablePropertySources) ContainsSource(ps IPropertySource) bool {
	return m.Contains(ps.GetName())
}

// Contains 判断是否存在指定名称的属性源
func (m *MutablePropertySources) Contains(name string) bool {
	m.lock.RLock()
	defer m.lock.RUnlock()

	pslist := m.propertySourceList.Value()
	for _, ps := range pslist {
		// if ps.GetName() == name {
		if ps.EqualsName(name) {
			return true
		}
	}
	return false
}

// GetPropertySources 获取属性源集合
func (m *MutablePropertySources) GetPropertySources() []IPropertySource {
	m.lock.RLock()
	defer m.lock.RUnlock()

	pslist := m.propertySourceList.Value()
	return pslist
}

// RangePropertySourceHandler 遍历处理属性源集合，由resolver遍历调，以从属性源集合中获取属性值
func (m *MutablePropertySources) RangePropertySourceHandler(handler func(ps IPropertySource) (bool, error)) error {
	// m.lock.RLock()
	// defer m.lock.RUnlock()

	// pslist := m.propertySourceList.Value()
	pslist := m.GetPropertySources()
	var handlererr error
	var end bool
	for _, ps := range pslist {
		end, handlererr = handler(ps)
		if end || handlererr != nil {
			// 若遍历结束或处理出错，则退出遍历
			break
		}
	}

	return handlererr
}

// 倒序遍历处理属性源集合，由resolver遍历调，以从属性源集合中获取属性值
func (m *MutablePropertySources) RangePropertySourceHandlerReverse(handler func(ps IPropertySource) (bool, error)) error {
	// m.lock.RLock()
	// defer m.lock.RUnlock()

	// pslist := m.propertySourceList.Value()
	pslist := m.GetPropertySources()
	var handlererr error
	var end bool
	for i := len(pslist) - 1; i >= 0; i-- {
		ps := pslist[i]
		end, handlererr = handler(ps)
		if end || handlererr != nil {
			// 若遍历结束或处理出错，则退出遍历
			break
		}
	}

	return handlererr
}

/* ========= 自实现方法 ======== */

// AddFirst 添加属性源到集合头部
func (m *MutablePropertySources) AddFirst(ps IPropertySource) {
	m.lock.Lock()
	defer m.lock.Unlock()
	m.removeIfPresent(ps.GetName())
	m.propertySourceList.AddIndex(0, ps)
}

func (m *MutablePropertySources) AddLast(ps IPropertySource) {
	m.lock.Lock()
	defer m.lock.Unlock()
	m.removeIfPresent(ps.GetName())
	m.propertySourceList.Add(ps)
}

func (m *MutablePropertySources) AddBefore(name string, ps IPropertySource) error {
	err := assertLegalRelativeAddition(name, ps)
	if err != nil {
		return err
	}
	m.lock.Lock()
	defer m.lock.Unlock()

	index := m.indexOfName(name)
	if index == -1 {
		return fmt.Errorf("PropertySource named '%s' not found", name)
	}
	m.removeIfPresent(ps.GetName())
	m.propertySourceList.AddIndex(index, ps)
	return nil
}

func (m *MutablePropertySources) AddAfter(name string, ps IPropertySource) error {
	err := assertLegalRelativeAddition(name, ps)
	if err != nil {
		return err
	}
	m.lock.Lock()
	defer m.lock.Unlock()
	index := m.indexOfName(name)
	if index == -1 {
		return fmt.Errorf("PropertySource named '%s' not found", name)
	}
	m.removeIfPresent(ps.GetName())
	m.propertySourceList.AddIndex(index+1, ps)
	return nil
}

func (m *MutablePropertySources) Remove(name string) {
	m.lock.Lock()
	defer m.lock.Unlock()
	index := m.indexOfName(name)
	m.propertySourceList.DeleteIndex(index)
}

func (m *MutablePropertySources) ReplaceSource(ps IPropertySource) error {
	return m.Replace(ps.GetName(), ps)
}
func (m *MutablePropertySources) Replace(name string, ps IPropertySource) error {
	m.lock.Lock()
	defer m.lock.Unlock()
	index := m.indexOfName(name)
	if index == -1 {
		return fmt.Errorf("PropertySource named '%s' not found", name)
	}
	m.propertySourceList.Set(index, ps)
	return nil
}
func (m *MutablePropertySources) RemoveIfPresent(toDelName string) {
	m.lock.Lock()
	defer m.lock.Unlock()
	m.removeIfPresent(toDelName)
}

// UpsertSourcePair 在单次写锁内原子替换或追加原属性源及其配对解密副本，消除并发读取时穿透读到密文的空窗期。
// 若 raw 已存在则原地替换，否则追加到末尾；当 decrypted 非空且含有解密键时，确保其紧邻 raw 之前；否则移除旧解密副本。
func (m *MutablePropertySources) UpsertSourcePair(raw IPropertySource, decrypted IPropertySource) error {
	if raw == nil {
		return fmt.Errorf("raw property source is nil")
	}
	m.lock.Lock()
	defer m.lock.Unlock()

	rawName := raw.GetName()
	if idx := m.indexOfName(rawName); idx >= 0 {
		m.propertySourceList.Set(idx, raw)
	} else {
		m.propertySourceList.Add(raw)
	}
	m.syncDecryptedPairLocked(rawName, decrypted)
	return nil
}

// InsertSourcePairAt 在单次写锁内将原属性源及其配对解密副本原子插入到 anchor 指定位置（after=true 插入其后，否则其前）。
// 若 anchor 不存在则返回错误；若 raw 已存在则先替换再同步解密副本。
func (m *MutablePropertySources) InsertSourcePairAt(anchor string, after bool, raw IPropertySource, decrypted IPropertySource) error {
	if raw == nil {
		return fmt.Errorf("raw property source is nil")
	}
	rawName := raw.GetName()
	if anchor == rawName {
		return fmt.Errorf("PropertySource named '%s' cannot be added relative to itself", anchor)
	}

	m.lock.Lock()
	defer m.lock.Unlock()

	if idx := m.indexOfName(rawName); idx >= 0 {
		m.propertySourceList.Set(idx, raw)
	} else {
		anchorIdx := m.indexOfName(anchor)
		if anchorIdx == -1 {
			return fmt.Errorf("PropertySource named '%s' not found", anchor)
		}
		insertIdx := anchorIdx
		if after {
			insertIdx = anchorIdx + 1
		}
		m.propertySourceList.AddIndex(insertIdx, raw)
	}
	m.syncDecryptedPairLocked(rawName, decrypted)
	return nil
}

func (m *MutablePropertySources) syncDecryptedPairLocked(rawName string, decrypted IPropertySource) {
	if decrypted == nil {
		return
	}
	decName := decrypted.GetName()
	m.removeIfPresent(decName)
	if len(decrypted.GetSource()) == 0 {
		return
	}
	if idx := m.indexOfName(rawName); idx >= 0 {
		m.propertySourceList.AddIndex(idx, decrypted)
	}
}

// Deprecated: 非并发安全的，不可外部调用
func (m *MutablePropertySources) removeIfPresent(toDelName string) {
	// m.lock.Lock()
	// defer m.lock.Unlock()
	// toDelName := ps.GetName()
	pslist := m.propertySourceList.Value()
	for _, ps := range pslist {
		if ps.GetName() == toDelName {
			m.propertySourceList.Delete(ps)
			return
		}
	}
}

// Deprecated: 非并发安全的，不可外部调用
func (m *MutablePropertySources) indexOfName(name string) int {
	pslist := m.propertySourceList.Value()
	for i, ps := range pslist {
		if ps.GetName() == name {
			return i
		}
	}
	return -1
}

// assertLegalRelativeAddition 断言相对添加是否合法，相对位置添加不可以添加到自身
func assertLegalRelativeAddition(name string, ps IPropertySource) error {
	newName := ps.GetName()
	if name == newName {
		return fmt.Errorf("PropertySource named '%s' cannot be added relative to itself", name)
	}
	return nil
}

package app

import (
	"sort"
	"sync"
	"time"

	"codesubtitle/internal/project"
)

// FileEntry 是一个已导入文件的只读副本。
// 注意：这里存的是上传上来的内容，不是用户磁盘上的路径，
// 程序任何地方都不会写回原文件。
type FileEntry struct {
	Path  string
	Lang  string
	Size  int64
	Lines []string
}

// Session 是一次导入产生的项目快照。
// 内容全在内存里，不落磁盘副本，所以没有任何临时目录要清理。
type Session struct {
	ID      string
	Files   map[string]*FileEntry
	Tree    []*project.Node
	Order   []string
	Created time.Time

	mu       sync.RWMutex
	lastUsed time.Time
}

// touch 记一次访问：回收按活动时间算，不能按导入时间算。
func (s *Session) touch() {
	s.mu.Lock()
	s.lastUsed = time.Now()
	s.mu.Unlock()
}

// usedAt 返回最后一次访问时间（没访问过就用创建时间）。
func (s *Session) usedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lastUsed.IsZero() {
		return s.Created
	}
	return s.lastUsed
}

// File 按相对路径取文件。
func (s *Session) File(p string) (*FileEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, ok := s.Files[p]
	return f, ok
}

// All 返回全部文件快照（副本），供架构图等只读分析使用。
func (s *Session) All() []*FileEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*FileEntry, 0, len(s.Files))
	for _, f := range s.Files {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// FirstPath 返回排序后的第一个文件，用于导入后自动打开。
func (s *Session) FirstPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.Order) == 0 {
		return ""
	}
	return s.Order[0]
}

type sessionManager struct {
	mu sync.RWMutex
	m  map[string]*Session
}

func newSessionManager() *sessionManager {
	return &sessionManager{m: make(map[string]*Session)}
}

func (sm *sessionManager) add(s *Session) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.m[s.ID] = s
}

// addTrimmed 登记会话并立刻把总数压到上限内，返回被淘汰的个数。
// 调用点就是这里，测试打这里才能锁住「不会只增不减」。
func (sm *sessionManager) addTrimmed(s *Session, max int) int {
	sm.add(s)
	return sm.trim(max)
}

func (sm *sessionManager) get(id string) (*Session, bool) {
	sm.mu.RLock()
	s, ok := sm.m[id]
	sm.mu.RUnlock()
	if ok {
		s.touch()
	}
	return s, ok
}

func (sm *sessionManager) all() []*Session {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	out := make([]*Session, 0, len(sm.m))
	for _, s := range sm.m {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// reclaim 清理长时间没被访问的会话，返回删掉的个数。
// 按 lastUsed 算而不是按 Created：用户正在读的项目不能因为「导入得早」被删。
func (sm *sessionManager) reclaim(maxAge time.Duration) int {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	deadline := time.Now().Add(-maxAge)
	n := 0
	for id, s := range sm.m {
		if s.usedAt().Before(deadline) {
			delete(sm.m, id)
			n++
		}
	}
	return n
}

// trim 把会话数压到 max 以内，按最后访问时间淘汰最旧的，返回淘汰个数。
// 前端只认最新一次导入，旧快照留着只会白占内存（每次导入上限 60MB）。
func (sm *sessionManager) trim(max int) int {
	if max <= 0 {
		return 0
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if len(sm.m) <= max {
		return 0
	}
	old := make([]*Session, 0, len(sm.m))
	for _, s := range sm.m {
		old = append(old, s)
	}
	sort.Slice(old, func(i, j int) bool { return old[i].usedAt().Before(old[j].usedAt()) })

	n := len(old) - max
	for i := 0; i < n; i++ {
		delete(sm.m, old[i].ID)
	}
	return n
}

// MaxSessions 是常驻会话上限：够用（来回切几份代码），又不会无限涨。
const MaxSessions = 8

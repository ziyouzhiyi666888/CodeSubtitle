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
type Session struct {
	ID      string
	Dir     string // 临时工作目录，仅用于放副本
	Files   map[string]*FileEntry
	Tree    []*project.Node
	Order   []string
	Created time.Time

	mu sync.RWMutex
}

// File 按相对路径取文件。
func (s *Session) File(p string) (*FileEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, ok := s.Files[p]
	return f, ok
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

func (sm *sessionManager) get(id string) (*Session, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	s, ok := sm.m[id]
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

// reclaim 清理过期的会话，同时回收临时目录，避免长时间运行后磁盘越占越多。
func (sm *sessionManager) reclaim(maxAge time.Duration) []string {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	deadline := time.Now().Add(-maxAge)
	var dirs []string
	for id, s := range sm.m {
		if s.Created.Before(deadline) {
			dirs = append(dirs, s.Dir)
			delete(sm.m, id)
		}
	}
	return dirs
}

// trim 把会话数压到 max 以内，按创建时间淘汰最旧的，返回其工作目录供调用方清理。
// 前端只认最新一次导入，旧快照留着只会白占内存（每次导入上限 60MB）。
func (sm *sessionManager) trim(max int) []string {
	if max <= 0 {
		return nil
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if len(sm.m) <= max {
		return nil
	}
	old := make([]*Session, 0, len(sm.m))
	for _, s := range sm.m {
		old = append(old, s)
	}
	sort.Slice(old, func(i, j int) bool { return old[i].Created.Before(old[j].Created) })

	var dirs []string
	for i := 0; i < len(old)-max; i++ {
		dirs = append(dirs, old[i].Dir)
		delete(sm.m, old[i].ID)
	}
	return dirs
}

// MaxSessions 是常驻会话上限：够用（来回切几份代码），又不会无限涨。
const MaxSessions = 8

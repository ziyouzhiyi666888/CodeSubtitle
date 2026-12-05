package app

import (
	"fmt"
	"testing"
	"time"
)

func TestTrimKeepsNewest(t *testing.T) {
	sm := newSessionManager()
	for i := 0; i < 10; i++ {
		sm.add(&Session{ID: fmt.Sprint(i), Created: time.Unix(int64(i), 0)})
	}
	if n := sm.trim(MaxSessions); n != 2 {
		t.Fatalf("超过上限应淘汰 2 个，实际 %d", n)
	}
	if _, ok := sm.get("0"); ok {
		t.Error("最旧的会话应被淘汰")
	}
	if _, ok := sm.get("9"); !ok {
		t.Error("最新的会话必须保留")
	}
	if _, ok := sm.get("2"); !ok {
		t.Error("边界内的会话不该被淘汰")
	}
}

// 调用点必须自己就压上限：如果 addTrimmed 退化成只 add，这条会挂。
func TestAddTrimmedCapsAtCallSite(t *testing.T) {
	sm := newSessionManager()
	for i := 0; i < MaxSessions+1; i++ {
		sm.addTrimmed(&Session{ID: fmt.Sprint(i), Created: time.Unix(int64(i), 0)}, MaxSessions)
	}
	if n := len(sm.all()); n != MaxSessions {
		t.Fatalf("第 %d 次导入后应只剩 %d 个会话，实际 %d", MaxSessions+1, MaxSessions, n)
	}
	if _, ok := sm.get(fmt.Sprint(MaxSessions)); !ok {
		t.Error("刚导入的会话必须保留")
	}
}

// 回收按最后访问时间算：正在读的老项目不能被删，闲置的才删。
func TestReclaimUsesLastUsed(t *testing.T) {
	sm := newSessionManager()
	old := time.Now().Add(-2 * time.Hour)

	active := &Session{ID: "active", Created: old}
	active.touch() // 刚刚访问过
	idle := &Session{ID: "idle", Created: old}
	sm.add(active)
	sm.add(idle)

	if n := sm.reclaim(time.Hour); n != 1 {
		t.Fatalf("应只回收 1 个闲置会话，实际 %d", n)
	}
	if _, ok := sm.get("active"); !ok {
		t.Error("两小时前导入但刚刚访问过的会话不能删")
	}
	if _, ok := sm.get("idle"); ok {
		t.Error("两小时没访问的会话应被回收")
	}
}

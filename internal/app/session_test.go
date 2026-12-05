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
	if dirs := sm.trim(MaxSessions); len(dirs) != 2 {
		t.Fatalf("超过上限应淘汰 2 个，实际 %d", len(dirs))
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

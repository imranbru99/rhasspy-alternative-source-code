package agent

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

// Every request has its own client, so a connection that nobody uses any more has to close by itself.
func TestUnusedConnectionsClose(t *testing.T) {
	old := idleFor
	idleFor = 50 * time.Millisecond
	defer func() { idleFor = old }()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer s.Close()
	before := runtime.NumGoroutine()
	for i := 0; i < 40; i++ {
		rs, err := Client(true, 5*time.Second).Get(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, rs.Body)
		_ = rs.Body.Close()
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if runtime.NumGoroutine() <= before+8 {
			return
		}
	}
	t.Fatalf("%d goroutines before, %d after", before, runtime.NumGoroutine())
}

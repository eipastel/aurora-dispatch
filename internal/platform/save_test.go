package platform

import (
	"path/filepath"
	"testing"
	"time"
)

// Every open session reads the file all the time, and Windows does not
// replace a file while somebody has it open.
func TestSaveWhileOtherSessionsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	for range 4 {
		go func() {
			defer func() { done <- struct{}{} }()
			for {
				select {
				case <-stop:
					return
				default:
					_, _ = Load(path)
					time.Sleep(time.Millisecond)
				}
			}
		}()
	}
	failed := 0
	for range 100 {
		if err := Save(path, Default()); err != nil {
			failed++
			t.Log(err)
		}
	}
	close(stop)
	for range 4 {
		<-done
	}
	if failed > 0 {
		t.Errorf("%d of 100 saves failed", failed)
	}
}

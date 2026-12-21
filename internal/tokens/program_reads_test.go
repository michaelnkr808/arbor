package tokens

import (
	"testing"
	"time"
)

func TestOneReadServesEveryAgent(t *testing.T) {
	since := time.UnixMilli(fixtureStart)
	figs := ReadOpenCode("testdata/opencode.db", []OpenCodeAgent{
		{Dir: "/work/b", Since: since},
		{Dir: "/work/c", Since: since},
		{Dir: "/work/a", Since: since},
		{Dir: "", Since: since},
	})
	if len(figs) != 2 || figs[0].Tokens != 880 || figs[2].Spent.In != 9100 {
		t.Errorf("figures %+v", figs)
	}
}

func TestStoredDoesNotHoldTheLockWhileReading(t *testing.T) {
	var c Cache
	c.Stored("a", "one", func() map[int]Figure {
		done := make(chan struct{})
		go func() {
			c.KeepStored(map[string]bool{"a": true})
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the cache lock was held during the read")
		}
		return nil
	})
}

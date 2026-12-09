package main

import (
	"testing"
	"time"
)

func TestJobStuck(t *testing.T) {
	t.Run("jobs.14 the stuck time is 15 minutes unless REEF_JOB_STUCK is set", func(t *testing.T) {
		t.Setenv("REEF_JOB_STUCK", "")
		got, err := jobStuck()
		if err != nil || got != 15*time.Minute {
			t.Errorf("jobStuck() = %v, %v; want 15m0s", got, err)
		}
	})
}

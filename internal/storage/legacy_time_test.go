package storage

import "testing"

func TestHistoricalDriverTimestampsKeepOriginalInstant(t *testing.T) {
	for input, expected := range map[string]string{
		"2026-10-14 05:15:23.643925 +0000 UTC": "2026-10-14T05:15:23.643925Z",
		"2026-10-14 13:15:23.643925 +0800 CST": "2026-10-14T05:15:23.643925Z",
		"2026-10-14 05:15:23 +0000 UTC":        "2026-10-14T05:15:23Z",
	} {
		got, err := timestamp(input)
		if err != nil || got != expected {
			t.Fatalf("timestamp normalization: %q %v", got, err)
		}
	}
	if _, err := timestamp("unknown"); err == nil {
		t.Fatal("accepted invalid historical timestamp")
	}
}

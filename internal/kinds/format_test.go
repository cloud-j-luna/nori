// Copyright The nori Authors
// SPDX-License-Identifier: Apache-2.0

package kinds

import (
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
)

func TestEnumText(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"known", enumText(ateapi.ActorState_ACTOR_STATE_RUNNING, "ACTOR_STATE_", "STATE"), "Running"},
		{"unspecified", enumText(ateapi.ActorState_ACTOR_STATE_UNSPECIFIED, "ACTOR_STATE_", "STATE"), "Unspecified"},
		{"multi word", enumText(ateapi.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_ENABLED, "GOLDEN_SNAPSHOT_MODE_", "MODE"), "Enabled"},
		{"unknown number", enumText(ateapi.ActorState(9), "ACTOR_STATE_", "STATE"), "STATE(9)"},
		{"negative number", enumText(ateapi.ActorState(-1), "ACTOR_STATE_", "STATE"), "STATE(-1)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Fatalf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		since time.Duration
		want  string
	}{
		{"seconds", 45 * time.Second, "45s"},
		{"zero", 0, "0s"},
		{"just under a minute", 59 * time.Second, "59s"},
		{"minutes", 12*time.Minute + 30*time.Second, "12m"},
		{"hours", 5*time.Hour + 59*time.Minute, "5h"},
		{"days", 3*24*time.Hour + 5*time.Hour, "3d"},
		{"future clamps to zero", -time.Minute, "0s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Age(now, now.Add(-tt.since)); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
	if got := Age(now, time.Time{}); got != "" {
		t.Fatalf("zero time = %q, want empty", got)
	}
}

func TestMemory(t *testing.T) {
	const mi, gi = 1 << 20, 1 << 30
	for _, tt := range []struct {
		bytes int64
		want  string
	}{
		{0, "0Mi"},
		{448 * mi, "448Mi"},
		{gi - 1, "1023Mi"},
		{gi, "1.0Gi"},
		{2560 * mi, "2.5Gi"},
	} {
		if got := memory(tt.bytes); got != tt.want {
			t.Errorf("memory(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
	for _, tt := range []struct {
		used, total int64
		want        string
	}{
		{0, 2560 * mi, "0/2.5Gi"},
		{448 * mi, 2560 * mi, "448Mi/2.5Gi"},
		{2 * gi, 2560 * mi, "2.0/2.5Gi"},
		{256 * mi, 512 * mi, "256/512Mi"},
	} {
		if got := memoryRatio(tt.used, tt.total); got != tt.want {
			t.Errorf("memoryRatio(%d, %d) = %q, want %q", tt.used, tt.total, got, tt.want)
		}
	}
}

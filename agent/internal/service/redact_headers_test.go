package service

import (
	"strings"
	"testing"
)

func TestRequestHeaderOptionsNeverReachTheStatus(t *testing.T) {
	in := "https://cdn.example/live.m3u8#variant=best&referer=https://r.example/?k=1&cookies=sid%3Dhunter2&headers=X-Token: supersecret|Y: z"
	got := redactURL(in)
	for _, secret := range []string{"hunter2", "supersecret", "r.example"} {
		if strings.Contains(got, secret) {
			t.Fatalf("%q leaked in %q", secret, got)
		}
	}
	if !strings.Contains(got, "variant=best") {
		t.Fatalf("harmless options must stay visible: %q", got)
	}
}

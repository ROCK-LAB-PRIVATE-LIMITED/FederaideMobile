package main

import "testing"

func TestVideoSettingsValidateAndPersistFrameCount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b := &bridge{}
	if result := b.videoSettings(""); result["frames"] != 10 {
		t.Fatalf("default frame count: %v", result)
	}
	if result := b.videoSettings("6"); result["frames"] != 6 {
		t.Fatalf("could not set frame count: %v", result)
	}
	if result := b.videoSettings("21"); result["code"] != "video_frames_invalid" {
		t.Fatalf("unsupported frame count accepted: %v", result)
	}
	if result := b.videoSettings(""); result["frames"] != 6 {
		t.Fatalf("frame count was not saved: %v", result)
	}
	if result := b.videoSettings("default"); result["frames"] != 10 {
		t.Fatalf("could not restore the default: %v", result)
	}
}

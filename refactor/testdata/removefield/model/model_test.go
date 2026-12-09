package model

import "testing"

func TestBuild(t *testing.T) {
	var record Record
	record.Score = 11 // rf:test-assign
	if record.Name != "" {
		t.Fatal("unexpected name")
	}
}

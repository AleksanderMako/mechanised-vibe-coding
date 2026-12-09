package model_test

import (
	"testing"

	"example.com/removefield/model"
)

func TestExternal(t *testing.T) {
	record, _ := model.Build(1)
	if record.Score < 0 { // rf:external-read
		t.Fatal("negative score")
	}
}

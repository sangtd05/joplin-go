package model

import (
	"strings"
	"testing"
)

func TestCompressChanges(t *testing.T) {
	changes := []Change{
		{Counter: 1, ItemID: "a", Type: ChangeTypeCreate, PreviousShareID: ""},
		{Counter: 2, ItemID: "a", Type: ChangeTypeUpdate, PreviousShareID: ""},
		{Counter: 3, ItemID: "a", Type: ChangeTypeUpdate, PreviousShareID: ""},
		{Counter: 4, ItemID: "b", Type: ChangeTypeCreate},
		{Counter: 5, ItemID: "b", Type: ChangeTypeDelete},
		{Counter: 6, ItemID: "c", Type: ChangeTypeUpdate, PreviousShareID: "s1"},
		{Counter: 7, ItemID: "c", Type: ChangeTypeUpdate, PreviousShareID: "s2"},
	}
	out := compressChanges(changes)
	var summary []string
	for _, ch := range out {
		summary = append(summary, ch.ItemID+":"+itoaTest(ch.Counter)+":"+itoaTest(int64(ch.Type)))
	}
	got := strings.Join(summary, ",")
	want := "a:1:1,b:5:3,c:6:2,c:7:2"
	if got != want {
		t.Fatalf("compress = %s, want %s", got, want)
	}
}

func itoaTest(n int64) string {
	return valueToString(n)
}

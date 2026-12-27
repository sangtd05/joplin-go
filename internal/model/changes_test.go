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

func TestCompressOldChangesDB(t *testing.T) {
	resetModelTestDB(t)
	day := int64(24 * 3600 * 1000)
	t1 := int64(1700000000000)
	t2 := t1 + day
	t3 := t2 + day
	t4 := t3 + day
	cutoff := t4 + 180*day
	t5 := cutoff + 10*day
	t6 := t5 + day

	insert := func(id, itemID, userID string, typ int, created int64) {
		t.Helper()
		if _, err := testDB.Exec(`INSERT INTO changes_2 (id, item_id, user_id, item_name, previous_share_id, item_type, type, updated_time, created_time) VALUES (?, ?, ?, ?, '', 1, ?, ?, ?)`,
			id, itemID, userID, itemID+".md", typ, created, created); err != nil {
			t.Fatal(err)
		}
	}
	note1 := "000000000000000000000000000000a1"
	note2 := "000000000000000000000000000000a2"
	shared := "000000000000000000000000000000a3"
	insert("00000000000000000000000000000001", note1, "u1", ChangeTypeCreate, t1)
	insert("00000000000000000000000000000002", note1, "u1", ChangeTypeUpdate, t2)
	insert("00000000000000000000000000000003", note1, "u1", ChangeTypeUpdate, t3)
	insert("00000000000000000000000000000004", note1, "u1", ChangeTypeUpdate, t4)
	insert("00000000000000000000000000000005", note2, "u2", ChangeTypeCreate, t2)
	insert("00000000000000000000000000000006", note2, "u2", ChangeTypeUpdate, t5)
	insert("00000000000000000000000000000007", note2, "u2", ChangeTypeUpdate, t6)
	insert("00000000000000000000000000000008", shared, "u1", ChangeTypeUpdate, t2)
	insert("00000000000000000000000000000009", shared, "u2", ChangeTypeUpdate, t2)
	insert("00000000000000000000000000000010", shared, "u1", ChangeTypeUpdate, t3)
	insert("00000000000000000000000000000011", shared, "u2", ChangeTypeUpdate, t3)

	svc := &Service{DB: testDB, Cfg: testCfg}
	deleted, err := svc.CompressOldChanges(testDB, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 4 {
		t.Fatalf("deleted = %d, want 4", deleted)
	}
	count := func(itemID string) int {
		var n int
		if err := testDB.QueryRow("SELECT COUNT(*) FROM changes_2 WHERE item_id = ?", itemID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(note1) != 2 || count(note2) != 3 || count(shared) != 2 {
		t.Fatalf("counts = note1:%d note2:%d shared:%d", count(note1), count(note2), count(shared))
	}
	var maxNote1 int64
	if err := testDB.QueryRow("SELECT MAX(created_time) FROM changes_2 WHERE item_id = ? AND type = ?", note1, ChangeTypeUpdate).Scan(&maxNote1); err != nil {
		t.Fatal(err)
	}
	if maxNote1 != t4 {
		t.Fatalf("note1 last update = %d, want %d", maxNote1, t4)
	}
	var oldShared int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM changes_2 WHERE item_id = ? AND created_time = ?", shared, t2).Scan(&oldShared); err != nil {
		t.Fatal(err)
	}
	if oldShared != 0 {
		t.Fatalf("old shared rows remain: %d", oldShared)
	}
	var newShared int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM changes_2 WHERE item_id = ? AND created_time = ?", shared, t3).Scan(&newShared); err != nil {
		t.Fatal(err)
	}
	if newShared != 2 {
		t.Fatalf("shared latest event rows = %d, want 2", newShared)
	}

	deleted, err = svc.CompressOldChanges(testDB, cutoff)
	if err != nil || deleted != 0 {
		t.Fatalf("second run deleted=%d err=%v", deleted, err)
	}
}

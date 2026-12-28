package model

import (
	"strconv"
	"strings"
	"testing"
)

func TestUpdateTotalSizesDB(t *testing.T) {
	resetModelTestDB(t)
	svc := &Service{DB: testDB, Cfg: testCfg}
	u1, err := svc.CreateUser(testDB, map[string]any{"email": "size1@localhost", "password": "size-pass-123"})
	if err != nil {
		t.Fatal(err)
	}
	u2, err := svc.CreateUser(testDB, map[string]any{"email": "size2@localhost", "password": "size-pass-123"})
	if err != nil {
		t.Fatal(err)
	}

	res1 := saveNote(t, svc, u1, "000000000000000000000000000000a1.md", "Note 1", "hello world")
	res2 := saveNote(t, svc, u1, "000000000000000000000000000000a2.md", "Note 2", strings.Repeat("abc", 100))
	res3 := saveNote(t, svc, u2, "000000000000000000000000000000b1.md", "Other", "other body")

	readTotal := func(id string) int64 {
		t.Helper()
		var n int64
		if err := testDB.QueryRow("SELECT total_item_size FROM users WHERE id = ?", id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if err := svc.UpdateTotalSizes(testDB); err != nil {
		t.Fatal(err)
	}
	wantU1 := res1.Item.ContentSize + res2.Item.ContentSize
	if got := readTotal(u1.ID); got != wantU1 {
		t.Fatalf("u1 total = %d, want %d", got, wantU1)
	}
	if got := readTotal(u2.ID); got != res3.Item.ContentSize {
		t.Fatalf("u2 total = %d, want %d", got, res3.Item.ContentSize)
	}
	calc, err := svc.CalculateUserTotalSize(testDB, u1.ID)
	if err != nil || calc != wantU1 {
		t.Fatalf("calculate = %d err=%v", calc, err)
	}

	var maxCounter int64
	if err := testDB.QueryRow("SELECT MAX(counter) FROM changes_2").Scan(&maxCounter); err != nil {
		t.Fatal(err)
	}
	val, ok, err := KVValue(testDB, totalSizesCounterKey)
	if err != nil || !ok {
		t.Fatalf("counter key missing: ok=%v err=%v", ok, err)
	}
	if val != strconv.FormatInt(maxCounter, 10) {
		t.Fatalf("counter = %s, want %d", val, maxCounter)
	}

	res4 := saveNote(t, svc, u1, "000000000000000000000000000000a3.md", "Note 3", "more")
	if err := svc.UpdateTotalSizes(testDB); err != nil {
		t.Fatal(err)
	}
	wantU1 += res4.Item.ContentSize
	if got := readTotal(u1.ID); got != wantU1 {
		t.Fatalf("u1 total after reload = %d, want %d", got, wantU1)
	}
	if got := readTotal(u2.ID); got != res3.Item.ContentSize {
		t.Fatalf("u2 total changed to %d", got)
	}

	if err := svc.UpdateTotalSizes(testDB); err != nil {
		t.Fatal(err)
	}
	if got := readTotal(u1.ID); got != wantU1 {
		t.Fatalf("u1 total after noop run = %d, want %d", got, wantU1)
	}
}

func TestProcessOrphanedItemsDB(t *testing.T) {
	resetModelTestDB(t)
	svc := &Service{DB: testDB, Cfg: testCfg}
	owner, err := svc.CreateUser(testDB, map[string]any{"email": "orphan-owner@localhost", "password": "orphan-pass-123"})
	if err != nil {
		t.Fatal(err)
	}

	normal := saveNote(t, svc, owner, "000000000000000000000000000000c1.md", "Normal", "normal body")

	insertRawItem := func(id, name, ownerID string, size int64) {
		t.Helper()
		now := nowMs()
		if _, err := testDB.Exec("INSERT INTO items (id, name, mime_type, updated_time, created_time, content, content_size, jop_id, jop_parent_id, jop_share_id, jop_type, jop_encryption_applied, jop_updated_time, owner_id, content_storage_id) VALUES (?, ?, 'text/markdown', ?, ?, ?, ?, ?, '', '', 1, 0, ?, ?, 1)",
			id, name, now, now, []byte{}, size, strings.TrimSuffix(name, ".md"), now, ownerID); err != nil {
			t.Fatal(err)
		}
	}
	restoreID := "000000000000000000000000000000c2"
	restoreName := restoreID + ".md"
	insertRawItem(restoreID, restoreName, owner.ID, 12)

	deletedOwner := "000000000000000000000000dead01"
	deleteID := "000000000000000000000000000000c3"
	deleteName := deleteID + ".md"
	insertRawItem(deleteID, deleteName, deletedOwner, 34)
	if _, err := testDB.Exec("INSERT INTO item_resources (item_id, resource_id) VALUES (?, ?)", deleteID, "000000000000000000000000000000d1"); err != nil {
		t.Fatal(err)
	}

	deleted, restored, err := svc.ProcessOrphanedItems(testDB, 2)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 || restored != 1 {
		t.Fatalf("deleted=%d restored=%d, want 1/1", deleted, restored)
	}

	var n int
	if err := testDB.QueryRow("SELECT COUNT(*) FROM user_items WHERE user_id = ? AND item_id = ?", owner.ID, restoreID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("restored user_items = %d, want 1", n)
	}
	if err := testDB.QueryRow("SELECT COUNT(*) FROM changes_2 WHERE item_id = ? AND type = ?", restoreID, ChangeTypeCreate).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("restore change rows = %d, want 1", n)
	}

	if err := testDB.QueryRow("SELECT COUNT(*) FROM items WHERE id = ?", deleteID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("orphan of deleted owner still present")
	}
	if err := testDB.QueryRow("SELECT COUNT(*) FROM item_resources WHERE item_id = ?", deleteID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("item_resources of deleted orphan still present")
	}

	if err := testDB.QueryRow("SELECT COUNT(*) FROM user_items WHERE item_id = ?", normal.Item.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("normal item user_items = %d, want 1", n)
	}

	deleted, restored, err = svc.ProcessOrphanedItems(testDB, 2)
	if err != nil || deleted != 0 || restored != 0 {
		t.Fatalf("second run deleted=%d restored=%d err=%v", deleted, restored, err)
	}
}

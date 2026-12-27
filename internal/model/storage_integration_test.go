package model

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"joplin-go/internal/storage"
)

func modelTestNoteSerialized(id, title, body string) string {
	fields := [][2]string{
		{"id", id},
		{"parent_id", ""},
		{"created_time", "2020-10-15T10:34:16.044Z"},
		{"updated_time", "2021-01-28T23:10:30.054Z"},
		{"user_created_time", "2020-10-15T10:34:16.044Z"},
		{"user_updated_time", "2021-01-28T23:10:30.054Z"},
		{"is_conflict", "0"},
		{"latitude", "0.00000000"},
		{"longitude", "0.00000000"},
		{"altitude", "0.0000"},
		{"author", ""},
		{"source", ""},
		{"source_url", ""},
		{"is_todo", "0"},
		{"todo_due", "0"},
		{"todo_completed", "0"},
		{"source_application", ""},
		{"application_data", ""},
		{"order", "0"},
		{"markup_language", "1"},
		{"is_shared", "0"},
		{"share_id", ""},
		{"conflict_original_id", ""},
		{"master_key_id", ""},
		{"user_data", ""},
		{"deleted_time", "0"},
		{"type_", "1"},
	}
	var lines []string
	for _, kv := range fields {
		lines = append(lines, kv[0]+": "+kv[1])
	}
	return title + "\n\n" + body + "\n\n" + strings.Join(lines, "\n")
}

func saveNote(t *testing.T, svc *Service, user *User, name, title, body string) *SaveResult {
	t.Helper()
	var res *SaveResult
	err := svc.WithTx(func(tx *sql.Tx) error {
		out, err := svc.SaveFromRawContent(tx, user, []SaveFromRawItem{{Name: name, Body: []byte(modelTestNoteSerialized(strings.TrimSuffix(name, ".md"), title, body))}}, "")
		if err != nil {
			return err
		}
		res = out[name]
		if res != nil && res.Err != nil {
			return res.Err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || res.Item == nil {
		t.Fatalf("no save result for %s", name)
	}
	return res
}

func TestFSStorageItemLifecycle(t *testing.T) {
	resetModelTestDB(t)
	dir := t.TempDir()
	drv, err := storage.Load("Type=Filesystem;Path=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := *testCfg
	svcDB := New(testDB, &cfg)
	user, err := svcDB.CreateUser(testDB, map[string]any{"email": "fs@localhost", "password": "fs-pass-123"})
	if err != nil {
		t.Fatal(err)
	}

	itemID := "000000000000000000000000000000a1"
	name := itemID + ".md"
	res := saveNote(t, svcDB, user, name, "DB Note", "stored in database")
	item := res.Item

	// Create another item after switching to filesystem storage
	svc := New(testDB, &cfg)
	svc.Storage = drv
	itemID2 := "000000000000000000000000000000a2"
	name2 := itemID2 + ".md"
	res2 := saveNote(t, svc, user, name2, "FS Note", "stored on disk")
	item2 := res2.Item

	var dbContent []byte
	var storageID int
	var contentSize int64
	if err := testDB.QueryRow("SELECT content, content_storage_id, content_size FROM items WHERE id = ?", item2.ID).Scan(&dbContent, &storageID, &contentSize); err != nil {
		t.Fatal(err)
	}
	if len(dbContent) != 0 || storageID != storage.ExternalStorageID || contentSize == 0 {
		t.Fatalf("db row: content=%d storage=%d size=%d", len(dbContent), storageID, contentSize)
	}
	ok, err := drv.Exists(item2.ID)
	if err != nil || !ok {
		t.Fatalf("file in storage: %v %v", ok, err)
	}
	raw, err := drv.Read(item2.ID)
	if err != nil || len(raw) != int(contentSize) {
		t.Fatalf("stored file: len=%d err=%v", len(raw), err)
	}

	// Loading content hydrates from filesystem
	loaded, err := svc.LoadItemWithContentByID(testDB, item2.ID)
	if err != nil || loaded == nil {
		t.Fatal(err)
	}
	if string(loaded.Content) != string(raw) {
		t.Fatalf("hydrated content mismatch")
	}
	jop, err := loaded.ToJoplinItem()
	if err != nil || jop["title"] != "FS Note" {
		t.Fatalf("joplin item = %v %v", jop, err)
	}
	items, err := svc.LoadItemsByNames(testDB, []string{user.ID}, []string{name2}, true)
	if err != nil || len(items) != 1 || len(items[0].Content) == 0 {
		t.Fatalf("LoadItemsByNames with content: %v %v", items, err)
	}

	// Old DB-stored item remains readable after enabling external storage
	loadedOld, err := svc.LoadItemWithContentByID(testDB, item.ID)
	if err != nil || loadedOld == nil || len(loadedOld.Content) == 0 {
		t.Fatalf("old db item unreadable: %v %v", loadedOld, err)
	}
	jopOld, _ := loadedOld.ToJoplinItem()
	if jopOld["title"] != "DB Note" {
		t.Fatalf("old title = %v", jopOld["title"])
	}

	// Update item stored on external storage
	saveNote(t, svc, user, name2, "FS Note Updated", "new body on disk")
	loaded, err = svc.LoadItemWithContentByID(testDB, item2.ID)
	if err != nil || loaded == nil {
		t.Fatal(err)
	}
	if jop, _ := loaded.ToJoplinItem(); jop["title"] != "FS Note Updated" || jop["body"] != "new body on disk" {
		t.Fatalf("updated item = %v", jop)
	}
	raw, _ = drv.Read(item2.ID)
	updated, _ := svc.LoadItemWithContentByID(testDB, item2.ID)
	if string(updated.Content) != string(raw) {
		t.Fatalf("stored object not updated")
	}

	// Deleting removes the stored object
	err = svc.WithTx(func(tx *sql.Tx) error {
		return svc.DeleteItems(tx, []string{item2.ID}, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	ok, _ = drv.Exists(item2.ID)
	if ok {
		t.Fatal("stored object should be deleted")
	}
	if gone, _ := svc.LoadItemWithContentByID(testDB, item2.ID); gone != nil {
		t.Fatal("db item should be deleted")
	}
	// DB-stored item still deleted normally
	err = svc.WithTx(func(tx *sql.Tx) error {
		return svc.DeleteItems(tx, []string{item.ID}, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if gone, _ := svc.LoadItemWithContentByID(testDB, item.ID); gone != nil {
		t.Fatal("db item should be deleted")
	}
	_ = fmt.Sprint(svcDB)
}

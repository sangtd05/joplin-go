package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"joplin-go/internal/config"
	"joplin-go/internal/model"
	"joplin-go/internal/store"
)

var testServer *model.Service
var testAPI *API
var testHTTP *httptest.Server

func TestMain(m *testing.M) {
	os.Setenv("APP_ENV", "dev")
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		dsn = "joplin:joplin@tcp(127.0.0.1:3306)/joplin_test?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true"
	}
	db, err := store.Open(dsn)
	if err != nil {
		log.Fatal(err)
	}
	if err := store.Wait(db, 20*time.Second); err != nil {
		log.Fatal(err)
	}
	if err := store.Migrate(db); err != nil {
		log.Fatal(err)
	}
	lockConn, err := db.Conn(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	var gotLock sql.NullInt64
	if err := lockConn.QueryRowContext(context.Background(), "SELECT GET_LOCK('joplin_test_suite', 120)").Scan(&gotLock); err != nil || gotLock.Int64 != 1 {
		log.Fatalf("could not acquire test database lock: %v", err)
	}
	releaseLock := func() {
		_, _ = lockConn.ExecContext(context.Background(), "SELECT RELEASE_LOCK('joplin_test_suite')")
		lockConn.Close()
	}
	cfg.DSN = dsn
	testServer = model.New(db, cfg)
	testAPI = newAPI(testServer)
	testHTTP = httptest.NewServer(testAPI.setupRoutes())
	code := m.Run()
	testHTTP.Close()
	releaseLock()
	os.Exit(code)
}

func resetDB(t *testing.T) {
	t.Helper()
	for _, table := range []string{"users", "sessions", "applications", "items", "user_items", "item_resources", "shares", "share_users", "changes_2", "key_values"} {
		if _, err := testServer.DB.Exec("DELETE FROM " + table); err != nil {
			t.Fatalf("reset %s: %v", table, err)
		}
	}
	testAPI.resetRateLimiters()
}

func createTestUser(t *testing.T, email string, isAdmin bool) (*model.User, *model.Session) {
	t.Helper()
	admin := 0
	if isAdmin {
		admin = 1
	}
	u, err := testServer.CreateUser(testServer.DB, map[string]any{
		"email":    email,
		"password": "password",
		"is_admin": admin,
	})
	if err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	sess, err := testServer.CreateSession(testServer.DB, u.ID, nil)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return u, sess
}

type apiResponse struct {
	Status  int
	Body    []byte
	Headers http.Header
}

func (r apiResponse) Map(t *testing.T) map[string]any {
	t.Helper()
	m := map[string]any{}
	if len(r.Body) == 0 {
		return m
	}
	dec := json.NewDecoder(bytes.NewReader(r.Body))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode response: %v (%s)", err, string(r.Body))
	}
	return m
}

func (r apiResponse) Str(t *testing.T) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(r.Body, &s); err != nil {
		t.Fatalf("decode string response: %v (%s)", err, string(r.Body))
	}
	return s
}

func apiDo(t *testing.T, method, path, sessionID string, body any, raw []byte, contentType string) apiResponse {
	t.Helper()
	var reader io.Reader
	if raw != nil {
		reader = bytes.NewReader(raw)
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
		if contentType == "" {
			contentType = "application/json"
		}
	}
	url := testHTTP.URL + "/" + strings.TrimPrefix(path, "/")
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if sessionID != "" {
		req.Header.Set("X-API-AUTH", sessionID)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return apiResponse{Status: resp.StatusCode, Body: b, Headers: resp.Header}
}

func getAPI(t *testing.T, path, sessionID string) apiResponse {
	t.Helper()
	return apiDo(t, "GET", path, sessionID, nil, nil, "")
}

func postAPI(t *testing.T, path, sessionID string, body any) apiResponse {
	t.Helper()
	return apiDo(t, "POST", path, sessionID, body, nil, "")
}

func putAPI(t *testing.T, path, sessionID string, body any) apiResponse {
	t.Helper()
	return apiDo(t, "PUT", path, sessionID, body, nil, "")
}

func patchAPI(t *testing.T, path, sessionID string, body any) apiResponse {
	t.Helper()
	return apiDo(t, "PATCH", path, sessionID, body, nil, "")
}

func delAPI(t *testing.T, path, sessionID string, body any) apiResponse {
	t.Helper()
	return apiDo(t, "DELETE", path, sessionID, body, nil, "")
}

func putItemContent(t *testing.T, sessionID, itemName, content string) apiResponse {
	t.Helper()
	return apiDo(t, "PUT", "api/items/root:/"+itemName+":/content", sessionID, nil, []byte(content), "application/octet-stream")
}

func expectStatus(t *testing.T, resp apiResponse, want int) {
	t.Helper()
	if resp.Status != want {
		t.Fatalf("status = %d, want %d, body = %s", resp.Status, want, string(resp.Body))
	}
}

func makeNoteSerialized(id, parentID, title, body, shareID string) string {
	if title == "" {
		title = "Title"
	}
	if body == "" {
		body = "Body"
	}
	return fmt.Sprintf(`%s

%s

id: %s
parent_id: %s
created_time: 2020-10-15T10:34:16.044Z
updated_time: 2021-01-28T23:10:30.054Z
is_conflict: 0
latitude: 0.00000000
longitude: 0.00000000
altitude: 0.0000
author: 
source_url: 
is_todo: 0
todo_due: 0
todo_completed: 0
source: 
source_application: 
application_data: 
order: 0
user_created_time: 2020-10-15T10:34:16.044Z
user_updated_time: 2021-01-28T23:10:30.054Z
encryption_cipher_text: 
encryption_applied: 0
markup_language: 1
is_shared: 0
share_id: %s
conflict_original_id: 
master_key_id: 
user_data: 
deleted_time: 0
is_locked: 0
extracted_resource_ids: 
type_: 1`, title, body, id, parentID, shareID)
}

func makeFolderSerialized(id, parentID, title, shareID string) string {
	if title == "" {
		title = "Folder"
	}
	return fmt.Sprintf(`%s

id: %s
created_time: 2020-11-11T18:44:14.534Z
updated_time: 2020-11-11T18:44:14.534Z
user_created_time: 2020-11-11T18:44:14.534Z
user_updated_time: 2020-11-11T18:44:14.534Z
encryption_cipher_text: 
encryption_applied: 0
parent_id: %s
deleted_time: 0
is_shared: 0
share_id: %s
user_data: 
master_key_id: 
icon: 
type_: 2`, title, id, parentID, shareID)
}

func TestPing(t *testing.T) {
	resetDB(t)
	resp := getAPI(t, "api/ping", "")
	expectStatus(t, resp, 200)
	m := resp.Map(t)
	if m["status"] != "ok" {
		t.Fatalf("ping = %v", m)
	}
}

func TestSessionsAndAuth(t *testing.T) {
	resetDB(t)
	user, _ := createTestUser(t, "user1@localhost", false)

	resp := postAPI(t, "api/sessions", "", map[string]any{"email": "user1@localhost", "password": "password", "platform": 2, "type": 1, "version": "3.8.1"})
	expectStatus(t, resp, 200)
	m := resp.Map(t)
	if m["user_id"] != user.ID {
		t.Fatalf("session user_id = %v", m["user_id"])
	}
	sessionID, _ := m["id"].(string)
	if sessionID == "" {
		t.Fatal("missing session id")
	}

	resp = postAPI(t, "api/sessions", "", map[string]any{"email": "user1@localhost", "password": "wrong"})
	expectStatus(t, resp, 403)
	if !strings.Contains(string(resp.Body), "Invalid email or password") {
		t.Fatalf("body = %s", resp.Body)
	}

	resp = postAPI(t, "api/sessions", "", map[string]any{"email": "unknown@localhost", "password": "password"})
	expectStatus(t, resp, 403)

	resp = getAPI(t, "api/users", "")
	expectStatus(t, resp, 403)

	resp = getAPI(t, "api/users", "invalid-session")
	expectStatus(t, resp, 403)
	if !strings.Contains(string(resp.Body), "Your session has expired") {
		t.Fatalf("body = %s", resp.Body)
	}

	resp = getAPI(t, "api/users/"+user.ID, sessionID)
	expectStatus(t, resp, 200)
	if resp.Map(t)["email"] != "user1@localhost" {
		t.Fatalf("user = %s", resp.Body)
	}

	testServer.DB.Exec("UPDATE users SET enabled = 0 WHERE id = ?", user.ID)
	resp = getAPI(t, "api/items/root:/x:/children", sessionID)
	expectStatus(t, resp, 403)
	if !strings.Contains(string(resp.Body), "This account is disabled") {
		t.Fatalf("disabled body = %s", resp.Body)
	}
}

func TestUsersAPI(t *testing.T) {
	resetDB(t)
	admin, adminSess := createTestUser(t, "admin@localhost", true)
	user2, user2Sess := createTestUser(t, "user2@localhost", false)

	resp := postAPI(t, "api/users", user2Sess.ID, map[string]any{"email": "new@localhost"})
	expectStatus(t, resp, 403)

	resp = postAPI(t, "api/users", adminSess.ID, map[string]any{"email": "new@localhost", "full_name": "New User"})
	expectStatus(t, resp, 200)
	created := resp.Map(t)
	newID, _ := created["id"].(string)
	if newID == "" || created["email"] != "new@localhost" {
		t.Fatalf("created = %s", resp.Body)
	}
	if _, has := created["password"]; has {
		t.Fatalf("password must not be returned: %s", resp.Body)
	}

	resp = getAPI(t, "api/users", adminSess.ID)
	expectStatus(t, resp, 200)
	items := resp.Map(t)["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("users count = %d", len(items))
	}

	resp = getAPI(t, "api/users", user2Sess.ID)
	expectStatus(t, resp, 403)

	resp = getAPI(t, "api/users/"+user2.ID, adminSess.ID)
	expectStatus(t, resp, 200)
	if resp.Map(t)["email"] != "user2@localhost" {
		t.Fatalf("user = %s", resp.Body)
	}

	resp = getAPI(t, "api/users/"+admin.ID, user2Sess.ID)
	expectStatus(t, resp, 403)

	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"full_name": "Renamed"})
	expectStatus(t, resp, 200)

	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"is_admin": 1})
	expectStatus(t, resp, 403)

	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"password": "newpassword", "current_password": "wrong"})
	expectStatus(t, resp, 422)

	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"password": "newpassword", "current_password": "password"})
	expectStatus(t, resp, 200)

	resp = postAPI(t, "api/sessions", "", map[string]any{"email": "user2@localhost", "password": "newpassword"})
	expectStatus(t, resp, 200)

	resp = patchAPI(t, "api/users/"+admin.ID, adminSess.ID, map[string]any{"is_admin": 0})
	expectStatus(t, resp, 403)

	resp = getAPI(t, "api/users/user2@localhost/public_key", adminSess.ID)
	expectStatus(t, resp, 400)

	resp = getAPI(t, "api/users/unknown@localhost/public_key", adminSess.ID)
	expectStatus(t, resp, 200)
	if len(resp.Body) != 0 {
		t.Fatalf("public key = %s", resp.Body)
	}
	resp = getAPI(t, "api/users/user2@localhost/public_key", "")
	expectStatus(t, resp, 403)

	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"email": "changed@localhost"})
	expectStatus(t, resp, 422)
	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"email": "a@localhost, b@localhost", "current_password": "newpassword"})
	expectStatus(t, resp, 422)
	resp = patchAPI(t, "api/users/"+user2.ID, user2Sess.ID, map[string]any{"email": "pending@localhost", "full_name": "Pending Name", "current_password": "newpassword"})
	expectStatus(t, resp, 200)
	u2, _ := testServer.LoadUserByID(testServer.DB, user2.ID)
	if u2.Email != "user2@localhost" || u2.FullName != "Pending Name" {
		t.Fatalf("pending email change user = %+v", u2)
	}
	pending, ok, _ := model.KVValue(testServer.DB, "newEmail::"+user2.ID)
	if !ok || pending != "pending@localhost" {
		t.Fatalf("pending email key = %q %v", pending, ok)
	}
	resp = patchAPI(t, "api/users/"+user2.ID, adminSess.ID, map[string]any{"email": "admin-changed@localhost"})
	expectStatus(t, resp, 200)
	u2, _ = testServer.LoadUserByID(testServer.DB, user2.ID)
	if u2.Email != "admin-changed@localhost" {
		t.Fatalf("admin email change = %+v", u2)
	}
	user2.Email = "admin-changed@localhost"
	user2.Password = "newpassword"
	user2Session := postAPI(t, "api/sessions", "", map[string]any{"email": "admin-changed@localhost", "password": "newpassword"}).Map(t)
	user2Sess = &model.Session{ID: user2Session["id"].(string), UserID: user2.ID}

	resp = delAPI(t, "api/users/"+admin.ID, adminSess.ID, nil)
	expectStatus(t, resp, 403)

	resp = delAPI(t, "api/users/"+user2.ID, user2Sess.ID, nil)
	expectStatus(t, resp, 403)

	resp = delAPI(t, "api/users/"+newID, adminSess.ID, nil)
	expectStatus(t, resp, 200)
}

func TestItemsCRUD(t *testing.T) {
	resetDB(t)
	user, sess := createTestUser(t, "user1@localhost", false)
	noteID := "00000000000000000000000000000001"
	folderID := "000000000000000000000000000000F1"
	serialized := makeNoteSerialized(noteID, folderID, "Title", "Body", "")

	resp := putItemContent(t, sess.ID, noteID+".md", serialized)
	expectStatus(t, resp, 200)
	m := resp.Map(t)
	if m["name"] != noteID+".md" || m["id"] == "" {
		t.Fatalf("put response = %s", resp.Body)
	}

	resp = getAPI(t, "api/items/root:/"+noteID+".md:", sess.ID)
	expectStatus(t, resp, 200)
	meta := resp.Map(t)
	if meta["name"] != noteID+".md" {
		t.Fatalf("meta = %s", resp.Body)
	}
	if meta["updated_time"] == nil || meta["created_time"] == nil {
		t.Fatalf("missing times: %s", resp.Body)
	}

	resp = getAPI(t, "api/items/root:/"+noteID+".md:/content", sess.ID)
	expectStatus(t, resp, 200)
	if string(resp.Body) != serialized {
		t.Fatalf("content mismatch:\n%s", string(resp.Body))
	}
	if ct := resp.Headers.Get("Content-Type"); ct != "application/octet-stream" && ct != "text/markdown" {
		t.Fatalf("content-type = %s", ct)
	}

	item, err := testServer.LoadItemByName(testServer.DB, user.ID, noteID+".md")
	if err != nil || item == nil {
		t.Fatalf("item load: %v %v", item, err)
	}
	if item.MimeType != "text/markdown" || item.JopID != noteID || item.JopParentID != folderID || item.JopType != model.ModelTypeNote || item.OwnerID != user.ID {
		t.Fatalf("item fields = %+v", item)
	}

	newParent := "000000000000000000000000000000F2"
	updated := makeNoteSerialized(noteID, newParent, "new title", "Body", "")
	resp = putItemContent(t, sess.ID, noteID+".md", updated)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/"+noteID+".md:/content", sess.ID)
	if string(resp.Body) != updated {
		t.Fatalf("updated content mismatch:\n%s", string(resp.Body))
	}

	resp = getAPI(t, "api/items/root:/:children", sess.ID)
	expectStatus(t, resp, 200)
	children := resp.Map(t)["items"].([]any)
	if len(children) != 1 {
		t.Fatalf("children = %s", resp.Body)
	}

	resp = delAPI(t, "api/items/root:/"+noteID+".md:", sess.ID, nil)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/"+noteID+".md:", sess.ID)
	expectStatus(t, resp, 404)

	resp = delAPI(t, "api/items/root:/nonexistent.md:", sess.ID, nil)
	expectStatus(t, resp, 200)
}

func TestItemsBatchAndErrors(t *testing.T) {
	resetDB(t)
	_, sess := createTestUser(t, "user1@localhost", false)
	id1 := "00000000000000000000000000000001"
	id2 := "00000000000000000000000000000002"

	resp := putAPI(t, "api/batch_items", sess.ID, map[string]any{
		"items": []map[string]any{
			{"name": id1 + ".md", "body": makeNoteSerialized(id1, "", "", "", "")},
			{"name": id2 + ".md", "body": makeNoteSerialized(id2, "", "", "", "")},
		},
	})
	expectStatus(t, resp, 200)
	out := resp.Map(t)["items"].(map[string]any)
	if len(out) != 2 {
		t.Fatalf("batch response = %s", resp.Body)
	}
	entry := out[id1+".md"].(map[string]any)
	if entry["item"] == nil || entry["error"] != nil {
		t.Fatalf("batch entry = %v", entry)
	}

	resp = putAPI(t, "api/batch_items", sess.ID, map[string]any{"items": "not-an-array"})
	expectStatus(t, resp, 400)

	resp = putAPI(t, "api/batch_items", sess.ID, map[string]any{"items": []map[string]any{{"name": "a.txt", "body": 123}}})
	expectStatus(t, resp, 400)

	big := strings.Repeat("x", 600*1024)
	resp = putAPI(t, "api/batch_items", sess.ID, map[string]any{"items": []map[string]any{{"name": "a.txt", "body": big}, {"name": "b.txt", "body": big}}})
	expectStatus(t, resp, 413)

	resp = putAPI(t, "api/batch_items", sess.ID, map[string]any{"items": []map[string]any{{"name": id1 + ".md", "body": makeNoteSerialized(id1, "", "", "", "")}}})
	expectStatus(t, resp, 200)

	resp = delAPI(t, "api/batch_items", sess.ID, map[string]any{"items": []string{id1 + ".md", id2 + ".md", "missing.md"}})
	expectStatus(t, resp, 200)
	delOut := resp.Map(t)["items"].(map[string]any)
	if _, ok := delOut[id1+".md"]; !ok {
		t.Fatalf("batch delete missing entry: %s", resp.Body)
	}
	if e, ok := delOut["missing.md"].(map[string]any); !ok || e["error"] == nil {
		t.Fatalf("missing entry should have error: %s", resp.Body)
	}
	resp = getAPI(t, "api/items/root:/"+id1+".md:", sess.ID)
	expectStatus(t, resp, 404)

	resp = delAPI(t, "api/batch_items", sess.ID, map[string]any{"items": []any{1}})
	expectStatus(t, resp, 400)
}

func TestItemValidation(t *testing.T) {
	resetDB(t)
	user, sess := createTestUser(t, "user1@localhost", false)
	id1 := "00000000000000000000000000000001"

	resp := putItemContent(t, sess.ID, id1+".md", makeNoteSerialized("00000000000000000000000000000002", "", "", "", ""))
	expectStatus(t, resp, 422)

	resp = putItemContent(t, sess.ID, id1+".md", makeFolderSerialized(id1, "", "", ""))
	expectStatus(t, resp, 200)

	resp = putItemContent(t, sess.ID, id1+".md", makeNoteSerialized(id1, "", "", "", ""))
	expectStatus(t, resp, 422)

	resp = putItemContent(t, sess.ID, "info.json", "content")
	expectStatus(t, resp, 200)
	resp = putAPI(t, "api/items/root:/info.json:/content?share_id="+uuidgen(), sess.ID, map[string]any{})
	expectStatus(t, resp, 422)

	resp = putItemContent(t, sess.ID, "00000000000000000000000000000002.md", makeNoteSerialized("00000000000000000000000000000002", "", "", "", "sharenonexistent"))
	expectStatus(t, resp, 422)

	resp = getAPI(t, "api/items/root/delta?limit=x", sess.ID)
	expectStatus(t, resp, 400)
	resp = getAPI(t, "api/items/root/delta?limit=0", sess.ID)
	expectStatus(t, resp, 400)
	resp = getAPI(t, "api/items/root/delta?limit=1001", sess.ID)
	expectStatus(t, resp, 400)

	resp = putItemContent(t, sess.ID, "00000000000000000000000000000002.md", makeNoteSerialized("00000000000000000000000000000002", "", "", "", ""))
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root/delta?limit=1", sess.ID)
	expectStatus(t, resp, 200)
	dm := resp.Map(t)
	if len(dm["items"].([]any)) != 1 || dm["has_more"] != true {
		t.Fatalf("delta = %s", resp.Body)
	}

	_, err := testServer.CreateUser(testServer.DB, map[string]any{"email": "size@localhost", "password": "password"})
	if err != nil {
		t.Fatal(err)
	}
	_ = user
}

func TestItemSizeLimits(t *testing.T) {
	resetDB(t)
	user, sess := createTestUser(t, "user1@localhost", false)
	id1 := "00000000000000000000000000000001"

	testServer.DB.Exec("UPDATE users SET max_item_size = 4 WHERE id = ?", user.ID)
	resp := putItemContent(t, sess.ID, id1+".md", makeNoteSerialized(id1, "", "", "12345", ""))
	expectStatus(t, resp, 413)

	testServer.DB.Exec("UPDATE users SET max_item_size = 10000 WHERE id = ?", user.ID)
	resp = putItemContent(t, sess.ID, id1+".md", makeNoteSerialized(id1, "", "", "12345", ""))
	expectStatus(t, resp, 200)

	testServer.DB.Exec("UPDATE users SET max_item_size = 0, max_total_item_size = 4 WHERE id = ?", user.ID)
	resp = putItemContent(t, sess.ID, "00000000000000000000000000000002.md", makeNoteSerialized("00000000000000000000000000000002", "", "", "12345", ""))
	expectStatus(t, resp, 413)

	testServer.DB.Exec("UPDATE users SET can_upload = 0 WHERE id = ?", user.ID)
	resp = putItemContent(t, sess.ID, "00000000000000000000000000000003.md", makeNoteSerialized("00000000000000000000000000000003", "", "", "", ""))
	expectStatus(t, resp, 403)
}

func TestLocks(t *testing.T) {
	resetDB(t)
	_, sess1 := createTestUser(t, "user1@localhost", false)
	_, sess2 := createTestUser(t, "user2@localhost", false)

	resp := getAPI(t, "api/locks", sess1.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 0 {
		t.Fatalf("initial locks = %s", resp.Body)
	}

	resp = postAPI(t, "api/locks", sess1.ID, map[string]any{"type": 1, "clientType": 1, "clientId": "client-a"})
	expectStatus(t, resp, 200)
	lock := resp.Map(t)
	if lock["id"] == "" || apiToInt(lock["type"]) != 1 {
		t.Fatalf("lock = %s", resp.Body)
	}

	resp = postAPI(t, "api/locks", sess1.ID, map[string]any{"type": 2, "clientType": 1, "clientId": "client-b"})
	expectStatus(t, resp, 409)
	if !strings.Contains(string(resp.Body), "hasSyncLock") {
		t.Fatalf("conflict = %s", resp.Body)
	}

	resp = postAPI(t, "api/locks", sess1.ID, map[string]any{"type": 2, "clientType": 1, "clientId": "client-a"})
	expectStatus(t, resp, 200)

	resp = postAPI(t, "api/locks", sess1.ID, map[string]any{"type": 1, "clientType": 1, "clientId": "client-b"})
	expectStatus(t, resp, 409)
	if !strings.Contains(string(resp.Body), "hasExclusiveLock") {
		t.Fatalf("conflict = %s", resp.Body)
	}

	resp = postAPI(t, "api/locks", sess2.ID, map[string]any{"type": 1, "clientType": 1, "clientId": "client-b"})
	expectStatus(t, resp, 200)

	resp = getAPI(t, "api/locks", sess1.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 1 {
		t.Fatalf("locks = %s", resp.Body)
	}

	resp = delAPI(t, "api/locks/1_1_client-a", sess1.ID, nil)
	expectStatus(t, resp, 200)
	resp = delAPI(t, "api/locks/2_1_client-a", sess1.ID, nil)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/locks", sess1.ID)
	if len(resp.Map(t)["items"].([]any)) != 0 {
		t.Fatalf("locks after release = %s", resp.Body)
	}

	resp = postAPI(t, "api/locks", sess1.ID, map[string]any{"type": 5, "clientType": 1, "clientId": "x"})
	expectStatus(t, resp, 422)
	resp = postAPI(t, "api/locks", sess1.ID, map[string]any{"type": 1, "clientType": 1, "clientId": "bad id!"})
	expectStatus(t, resp, 422)
}

func TestDelta(t *testing.T) {
	resetDB(t)
	_, sess := createTestUser(t, "user1@localhost", false)
	id1 := "00000000000000000000000000000001"

	resp := putItemContent(t, sess.ID, id1+".md", makeNoteSerialized(id1, "", "Title", "Body", ""))
	expectStatus(t, resp, 200)

	resp = getAPI(t, "api/items/root/delta", sess.ID)
	expectStatus(t, resp, 200)
	dm := resp.Map(t)
	items := dm["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("delta = %s", resp.Body)
	}
	ch := items[0].(map[string]any)
	if ch["item_name"] != id1+".md" || apiToInt(ch["type"]) != model.ChangeTypeCreate || apiToInt(ch["type"]) != 1 {
		t.Fatalf("change = %v", ch)
	}
	if _, has := ch["jop_updated_time"]; !has {
		t.Fatalf("missing jop_updated_time: %v", ch)
	}
	cursor, _ := dm["cursor"].(string)
	if cursor == "" {
		t.Fatalf("missing cursor: %s", resp.Body)
	}

	resp = putItemContent(t, sess.ID, id1+".md", makeNoteSerialized(id1, "", "Updated", "Body", ""))
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root/delta?cursor="+cursor, sess.ID)
	expectStatus(t, resp, 200)
	items = resp.Map(t)["items"].([]any)
	if len(items) != 1 || apiToInt(items[0].(map[string]any)["type"]) != model.ChangeTypeUpdate {
		t.Fatalf("delta update = %s", resp.Body)
	}
	cursor = resp.Map(t)["cursor"].(string)

	resp = delAPI(t, "api/items/root:/"+id1+".md:", sess.ID, nil)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root/delta?cursor="+cursor, sess.ID)
	expectStatus(t, resp, 200)
	items = resp.Map(t)["items"].([]any)
	if len(items) != 1 || apiToInt(items[0].(map[string]any)["type"]) != model.ChangeTypeDelete {
		t.Fatalf("delta delete = %s", resp.Body)
	}

	resp = getAPI(t, "api/items/root/delta?cursor=deadbeefdeadbeefdeadbe", sess.ID)
	expectStatus(t, resp, 400)
	if !strings.Contains(string(resp.Body), "resyncRequired") {
		t.Fatalf("invalid cursor = %s", resp.Body)
	}
}

func TestShares(t *testing.T) {
	resetDB(t)
	user1, sess1 := createTestUser(t, "user1@localhost", false)
	user2, sess2 := createTestUser(t, "user2@localhost", false)
	folderID := "000000000000000000000000000000F1"
	noteID := "00000000000000000000000000000001"

	resp := putItemContent(t, sess1.ID, folderID+".md", makeFolderSerialized(folderID, "", "My Folder", ""))
	expectStatus(t, resp, 200)
	resp = putItemContent(t, sess1.ID, noteID+".md", makeNoteSerialized(noteID, folderID, "Title", "Body", ""))
	expectStatus(t, resp, 200)

	resp = postAPI(t, "api/shares", sess1.ID, map[string]any{"folder_id": folderID})
	expectStatus(t, resp, 200)
	share := resp.Map(t)
	shareID, _ := share["id"].(string)
	if shareID == "" || apiToInt(share["type"]) != model.ShareTypeFolder || share["folder_id"] != folderID || share["owner_id"] != user1.ID {
		t.Fatalf("share = %s", resp.Body)
	}

	resp = postAPI(t, "api/shares", sess1.ID, map[string]any{"folder_id": folderID})
	expectStatus(t, resp, 200)
	if resp.Map(t)["id"] != shareID {
		t.Fatalf("share should be idempotent: %s", resp.Body)
	}

	resp = postAPI(t, "api/shares", sess1.ID, map[string]any{})
	expectStatus(t, resp, 400)

	resp = putItemContent(t, sess1.ID, folderID+".md", makeFolderSerialized(folderID, "", "My Folder", shareID))
	expectStatus(t, resp, 200)
	resp = putItemContent(t, sess1.ID, noteID+".md", makeNoteSerialized(noteID, folderID, "Title", "Body", shareID))
	expectStatus(t, resp, 200)

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": "unknown@localhost"})
	expectStatus(t, resp, 404)

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess2.ID, map[string]any{"email": "user2@localhost"})
	expectStatus(t, resp, 403)

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": "user2@localhost"})
	expectStatus(t, resp, 200)
	shareUser := resp.Map(t)
	shareUserID, _ := shareUser["id"].(string)
	if shareUserID == "" || apiToInt(shareUser["status"]) != model.ShareUserStatusWaiting || shareUser["user_id"] != user2.ID {
		t.Fatalf("share user = %s", resp.Body)
	}

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": "user2@localhost"})
	expectStatus(t, resp, 403)

	resp = getAPI(t, "api/share_users", sess2.ID)
	expectStatus(t, resp, 200)
	suList := resp.Map(t)["items"].([]any)
	if len(suList) != 1 {
		t.Fatalf("share_users = %s", resp.Body)
	}
	suItem := suList[0].(map[string]any)
	if apiToInt(suItem["status"]) != model.ShareUserStatusWaiting || suItem["can_read"] != json.Number("1") {
		t.Fatalf("share_user item = %v", suItem)
	}

	resp = patchAPI(t, "api/share_users/"+shareUserID, sess1.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 403)

	resp = patchAPI(t, "api/share_users/"+shareUserID, sess2.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 200)
	if apiToInt(resp.Map(t)["status"]) != model.ShareUserStatusAccepted {
		t.Fatalf("accept = %s", resp.Body)
	}

	resp = getAPI(t, "api/items/root:/:children", sess2.ID)
	expectStatus(t, resp, 200)
	children := resp.Map(t)["items"].([]any)
	if len(children) != 2 {
		t.Fatalf("recipient children = %s", resp.Body)
	}

	resp = getAPI(t, "api/items/root:/"+noteID+".md:/content", sess2.ID)
	expectStatus(t, resp, 200)
	if string(resp.Body) != makeNoteSerialized(noteID, folderID, "Title", "Body", shareID) {
		t.Fatalf("recipient content = %s", resp.Body)
	}

	resp = getAPI(t, "api/items/root/delta", sess2.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) < 2 {
		t.Fatalf("recipient delta = %s", resp.Body)
	}

	updatedNote := makeNoteSerialized(noteID, folderID, "Shared update", "Body", shareID)
	resp = putItemContent(t, sess1.ID, noteID+".md", updatedNote)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/"+noteID+".md:/content", sess2.ID)
	expectStatus(t, resp, 200)
	if string(resp.Body) != updatedNote {
		t.Fatalf("recipient updated content = %s", resp.Body)
	}

	resp = getAPI(t, "api/shares", sess2.ID)
	expectStatus(t, resp, 200)
	parts := resp.Map(t)["items"].([]any)
	if len(parts) != 1 || parts[0].(map[string]any)["id"] != shareID {
		t.Fatalf("participated shares = %s", resp.Body)
	}

	resp = getAPI(t, "api/shares/"+shareID+"/users", sess1.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 1 {
		t.Fatalf("share users list = %s", resp.Body)
	}

	resp = delAPI(t, "api/items/root:/"+folderID+".md:", sess2.ID, nil)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/shares/"+shareID+"/users", sess1.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 0 {
		t.Fatalf("after leave = %s", resp.Body)
	}
	resp = getAPI(t, "api/items/root:/"+folderID+".md:", sess1.ID)
	expectStatus(t, resp, 200)

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": "user2@localhost"})
	expectStatus(t, resp, 200)
	su2ID := resp.Map(t)["id"].(string)
	resp = patchAPI(t, "api/share_users/"+su2ID, sess2.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/:children", sess2.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 2 {
		t.Fatalf("recipient children after re-accept = %s", resp.Body)
	}
	resp = delAPI(t, "api/shares/"+shareID, sess2.ID, nil)
	expectStatus(t, resp, 403)
	resp = delAPI(t, "api/shares/"+shareID, sess1.ID, nil)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/:children", sess2.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 0 {
		t.Fatalf("recipient children after share delete = %s", resp.Body)
	}
}

func TestPublishedShares(t *testing.T) {
	resetDB(t)
	_, sess := createTestUser(t, "user1@localhost", false)
	folderID := "000000000000000000000000000000F1"
	noteID := "00000000000000000000000000000001"

	resp := putItemContent(t, sess.ID, folderID+".md", makeFolderSerialized(folderID, "", "My Folder", ""))
	expectStatus(t, resp, 200)
	resp = putItemContent(t, sess.ID, noteID+".md", makeNoteSerialized(noteID, "", "Title", "Body", ""))
	expectStatus(t, resp, 200)

	resp = postAPI(t, "api/shares", sess.ID, map[string]any{"folder_id": folderID, "type": model.ShareTypePublishedFolder})
	expectStatus(t, resp, 200)
	share := resp.Map(t)
	pubFolderShareID := share["id"].(string)
	if apiToInt(share["type"]) != model.ShareTypePublishedFolder {
		t.Fatalf("published folder share = %s", resp.Body)
	}

	resp = getAPI(t, "api/shares/"+pubFolderShareID, "")
	expectStatus(t, resp, 200)
	anon := resp.Map(t)
	if anon["id"] != pubFolderShareID || anon["owner_id"] != nil {
		t.Fatalf("anon share = %s", resp.Body)
	}
	resp = getAPI(t, "api/shares/"+pubFolderShareID, sess.ID)
	expectStatus(t, resp, 200)
	if resp.Map(t)["owner_id"] == nil {
		t.Fatalf("owner share = %s", resp.Body)
	}

	resp = postAPI(t, "api/shares", sess.ID, map[string]any{"note_id": noteID})
	expectStatus(t, resp, 200)
	noteShare := resp.Map(t)
	noteShareID := noteShare["id"].(string)
	if apiToInt(noteShare["type"]) != model.ShareTypeNote || noteShare["note_id"] != noteID {
		t.Fatalf("note share = %s", resp.Body)
	}

	resp = getAPI(t, "api/shares/"+noteShareID, "")
	expectStatus(t, resp, 200)
	if resp.Map(t)["owner_id"] != nil {
		t.Fatalf("anon note share = %s", resp.Body)
	}

	resp = postAPI(t, "api/shares", sess.ID, map[string]any{"note_id": noteID})
	expectStatus(t, resp, 200)
	if resp.Map(t)["id"] != noteShareID {
		t.Fatalf("note share should be idempotent = %s", resp.Body)
	}

	resp = delAPI(t, "api/shares/"+pubFolderShareID, "", nil)
	expectStatus(t, resp, 403)
	resp = getAPI(t, "api/shares/"+uuidgen(), "")
	expectStatus(t, resp, 404)
}

func TestEventsAndRootDelete(t *testing.T) {
	resetDB(t)
	_, sess := createTestUser(t, "user1@localhost", false)
	id1 := "00000000000000000000000000000001"
	putItemContent(t, sess.ID, id1+".md", makeNoteSerialized(id1, "", "", "", ""))

	resp := postAPI(t, "api/events", sess.ID, map[string]any{"name": "syncStart"})
	expectStatus(t, resp, 200)
	resp = postAPI(t, "api/events", sess.ID, map[string]any{"name": "unknown"})
	expectStatus(t, resp, 404)

	resp = delAPI(t, "api/items/root", sess.ID, nil)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/:children", sess.ID)
	expectStatus(t, resp, 200)
	if len(resp.Map(t)["items"].([]any)) != 0 {
		t.Fatalf("root delete children = %s", resp.Body)
	}
}

func TestClientFlow(t *testing.T) {
	resetDB(t)
	_, sess := createTestUser(t, "user1@localhost", false)

	resp := putItemContent(t, sess.ID, "testing.txt", "testing")
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/testing.txt:/content", sess.ID)
	expectStatus(t, resp, 200)
	if string(resp.Body) != "testing" {
		t.Fatalf("testing.txt = %s", resp.Body)
	}
	resp = delAPI(t, "api/items/root:/testing.txt:", sess.ID, nil)
	expectStatus(t, resp, 200)

	infoJSON := `{"version":3,"e2ee":{"value":{"enabled":0}}}`
	resp = putItemContent(t, sess.ID, "info.json", infoJSON)
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/info.json:/content", sess.ID)
	if string(resp.Body) != infoJSON {
		t.Fatalf("info.json = %s", resp.Body)
	}

	folderID := "000000000000000000000000000000F1"
	noteID := "00000000000000000000000000000001"
	resourceID := "000000000000000000000000000000E1"

	resp = putItemContent(t, sess.ID, folderID+".md", makeFolderSerialized(folderID, "", "Folder", ""))
	expectStatus(t, resp, 200)

	noteSerialized := makeNoteSerialized(noteID, folderID, "Note", "Linked [res](:/"+resourceID+")", "")
	resp = putItemContent(t, sess.ID, noteID+".md", noteSerialized)
	expectStatus(t, resp, 200)

	resp = putItemContent(t, sess.ID, ".resource/"+resourceID, "binary-resource-data")
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/items/root:/.resource/"+resourceID+":/content", sess.ID)
	expectStatus(t, resp, 200)
	if string(resp.Body) != "binary-resource-data" {
		t.Fatalf("resource content = %q", string(resp.Body))
	}

	var resCount int
	testServer.DB.QueryRow("SELECT COUNT(*) FROM item_resources WHERE resource_id = ?", resourceID).Scan(&resCount)
	if resCount != 1 {
		t.Fatalf("item_resources count = %d", resCount)
	}

	resp = postAPI(t, "api/locks", sess.ID, map[string]any{"type": 1, "clientType": 1, "clientId": "0123456789abcdef0123456789abcdef"})
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/locks", sess.ID)
	if len(resp.Map(t)["items"].([]any)) != 1 {
		t.Fatalf("locks = %s", resp.Body)
	}
	resp = delAPI(t, "api/locks/1_1_0123456789abcdef0123456789abcdef", sess.ID, nil)
	expectStatus(t, resp, 200)

	resp = getAPI(t, "api/items/root:/:/children?limit=3", sess.ID)
	expectStatus(t, resp, 200)
	children := resp.Map(t)
	if len(children["items"].([]any)) != 3 || children["has_more"] != true {
		t.Fatalf("children = %s", resp.Body)
	}
	cursor := children["cursor"].(string)
	resp = getAPI(t, "api/items/root:/:/children?cursor="+cursor, sess.ID)
	expectStatus(t, resp, 200)
	rest := resp.Map(t)
	if len(rest["items"].([]any)) != 1 || rest["has_more"] != false {
		t.Fatalf("children page 2 = %s", resp.Body)
	}
	allNames := map[string]bool{}
	for _, it := range append(children["items"].([]any), rest["items"].([]any)...) {
		allNames[it.(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"info.json", ".resource/" + resourceID, folderID + ".md", noteID + ".md"} {
		if !allNames[name] {
			t.Fatalf("missing child %s in %v", name, allNames)
		}
	}

	resp = postAPI(t, "api/debug", "", map[string]any{"action": "clearKeyValues"})
	expectStatus(t, resp, 200)
	resp = getAPI(t, "api/locks", sess.ID)
	if len(resp.Map(t)["items"].([]any)) != 0 {
		t.Fatalf("locks after clearKeyValues = %s", resp.Body)
	}
}

func TestConcurrentItemOperations(t *testing.T) {
	resetDB(t)
	user, sess := createTestUser(t, "user1@localhost", false)

	ids := []string{
		"00000000000000000000000000000001",
		"00000000000000000000000000000002",
		"00000000000000000000000000000003",
	}
	for _, id := range ids {
		resp := putItemContent(t, sess.ID, id+".md", makeNoteSerialized(id, "", "Title", "Body", ""))
		expectStatus(t, resp, 200)
	}

	var wg sync.WaitGroup
	statuses := make([]int, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			target := ids[0]
			if idx >= 2 {
				target = ids[1]
			}
			resp := delAPI(t, "api/items/root:/"+target+".md:", sess.ID, nil)
			statuses[idx] = resp.Status
		}(i)
	}
	wg.Wait()
	for i, st := range statuses {
		if st != 200 {
			t.Fatalf("concurrent delete %d status = %d", i, st)
		}
	}

	for _, id := range ids[:2] {
		item, err := testServer.LoadItemByName(testServer.DB, user.ID, id+".md")
		if err != nil {
			t.Fatal(err)
		}
		if item != nil {
			t.Fatalf("item %s should have been deleted", id)
		}
	}
	item3, err := testServer.LoadItemByName(testServer.DB, user.ID, ids[2]+".md")
	if err != nil || item3 == nil {
		t.Fatalf("item3 should still exist: %v %v", item3, err)
	}

	var dupCount int
	testServer.DB.QueryRow("SELECT COUNT(*) FROM user_items ui LEFT JOIN items i ON i.id = ui.item_id WHERE i.id IS NULL").Scan(&dupCount)
	if dupCount != 0 {
		t.Fatalf("orphaned user_items = %d", dupCount)
	}
}

func TestSharePermissionErrors(t *testing.T) {
	resetDB(t)
	user1, sess1 := createTestUser(t, "user1@localhost", false)
	user2, sess2 := createTestUser(t, "user2@localhost", false)
	_, sess3 := createTestUser(t, "user3@localhost", false)
	folderID := "000000000000000000000000000000F1"

	resp := putItemContent(t, sess1.ID, folderID+".md", makeFolderSerialized(folderID, "", "My Folder", ""))
	expectStatus(t, resp, 200)
	resp = postAPI(t, "api/shares", sess1.ID, map[string]any{"folder_id": folderID})
	expectStatus(t, resp, 200)
	shareID := resp.Map(t)["id"].(string)

	r1 := postAPI(t, "api/shares/"+shareID+"/users", sess3.ID, map[string]any{"email": user2.Email})
	expectStatus(t, r1, 403)
	r2 := postAPI(t, "api/shares/"+shareID+"/users", sess3.ID, map[string]any{"email": "does-not-exist@example.com"})
	expectStatus(t, r2, 403)
	if strings.TrimSpace(string(r1.Body)) != strings.TrimSpace(string(r2.Body)) {
		t.Fatalf("responses differ: %s vs %s", r1.Body, r2.Body)
	}

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": user2.Email})
	expectStatus(t, resp, 200)
	shareUserID := resp.Map(t)["id"].(string)

	resp = patchAPI(t, "api/share_users/"+shareUserID, sess1.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 403)

	resp = patchAPI(t, "api/share_users/"+shareUserID, sess3.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 403)

	resp = patchAPI(t, "api/share_users/"+shareUserID, sess2.ID, map[string]any{"status": "accepted"})
	expectStatus(t, resp, 400)

	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": user1.Email})
	expectStatus(t, resp, 403)

	testServer.DB.Exec("UPDATE users SET enabled = 0 WHERE id = ?", user1.ID)
	resp = patchAPI(t, "api/share_users/"+shareUserID, sess2.ID, map[string]any{"status": "1"})
	expectStatus(t, resp, 403)
	testServer.DB.Exec("UPDATE users SET enabled = 1 WHERE id = ?", user1.ID)

	resp = patchAPI(t, "api/share_users/"+shareUserID, sess2.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 200)
	resp = patchAPI(t, "api/share_users/"+shareUserID, sess2.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 400)
}

func TestSharedDeltaBothDirections(t *testing.T) {
	resetDB(t)
	user1, sess1 := createTestUser(t, "user1@localhost", false)
	user2, sess2 := createTestUser(t, "user2@localhost", false)
	folderID := "000000000000000000000000000000F1"
	noteID := "00000000000000000000000000000001"

	putItemContent(t, sess1.ID, folderID+".md", makeFolderSerialized(folderID, "", "Folder", ""))
	putItemContent(t, sess1.ID, noteID+".md", makeNoteSerialized(noteID, folderID, "Title", "Body", ""))
	resp := postAPI(t, "api/shares", sess1.ID, map[string]any{"folder_id": folderID})
	expectStatus(t, resp, 200)
	shareID := resp.Map(t)["id"].(string)
	putItemContent(t, sess1.ID, folderID+".md", makeFolderSerialized(folderID, "", "Folder", shareID))
	putItemContent(t, sess1.ID, noteID+".md", makeNoteSerialized(noteID, folderID, "Title", "Body", shareID))
	resp = postAPI(t, "api/shares/"+shareID+"/users", sess1.ID, map[string]any{"email": user2.Email})
	expectStatus(t, resp, 200)
	suID := resp.Map(t)["id"].(string)
	resp = patchAPI(t, "api/share_users/"+suID, sess2.ID, map[string]any{"status": model.ShareUserStatusAccepted})
	expectStatus(t, resp, 200)

	resp1 := getAPI(t, "api/items/root:/:"+"/delta", sess1.ID)
	expectStatus(t, resp1, 200)
	cursor1 := resp1.Map(t)["cursor"].(string)
	resp2 := getAPI(t, "api/items/root/delta", sess2.ID)
	expectStatus(t, resp2, 200)
	cursor2 := resp2.Map(t)["cursor"].(string)
	if cursor1 == "" || cursor2 == "" {
		t.Fatalf("cursors: %s / %s", resp1.Body, resp2.Body)
	}

	resp = putItemContent(t, sess1.ID, noteID+".md", makeNoteSerialized(noteID, folderID, "modified by user 1", "Body", shareID))
	expectStatus(t, resp, 200)
	d1 := getAPI(t, "api/items/root/delta?cursor="+cursor1, sess1.ID)
	d2 := getAPI(t, "api/items/root/delta?cursor="+cursor2, sess2.ID)
	expectStatus(t, d1, 200)
	expectStatus(t, d2, 200)
	i1 := d1.Map(t)["items"].([]any)
	i2 := d2.Map(t)["items"].([]any)
	if len(i1) != 1 || len(i2) != 1 {
		t.Fatalf("delta after update: %s / %s", d1.Body, d2.Body)
	}
	if apiToInt(i1[0].(map[string]any)["type"]) != model.ChangeTypeUpdate || apiToInt(i2[0].(map[string]any)["type"]) != model.ChangeTypeUpdate {
		t.Fatalf("delta types: %v / %v", i1[0], i2[0])
	}
	if i1[0].(map[string]any)["updated_time"] != i2[0].(map[string]any)["updated_time"] {
		t.Fatalf("updated_time differs: %v / %v", i1[0], i2[0])
	}
	cursor1 = d1.Map(t)["cursor"].(string)
	cursor2 = d2.Map(t)["cursor"].(string)

	resp = putItemContent(t, sess2.ID, noteID+".md", makeNoteSerialized(noteID, folderID, "modified by user 2", "Body", shareID))
	expectStatus(t, resp, 200)
	d1 = getAPI(t, "api/items/root/delta?cursor="+cursor1, sess1.ID)
	d2 = getAPI(t, "api/items/root/delta?cursor="+cursor2, sess2.ID)
	i1 = d1.Map(t)["items"].([]any)
	i2 = d2.Map(t)["items"].([]any)
	if len(i1) != 1 || len(i2) != 1 || apiToInt(i1[0].(map[string]any)["type"]) != model.ChangeTypeUpdate {
		t.Fatalf("delta after sharee update: %s / %s", d1.Body, d2.Body)
	}
	cursor1 = d1.Map(t)["cursor"].(string)

	note2ID := "00000000000000000000000000000002"
	newFolderID := "000000000000000000000000000000F2"
	putItemContent(t, sess2.ID, newFolderID+".md", makeFolderSerialized(newFolderID, "", "Recipient folder", ""))
	putItemContent(t, sess2.ID, note2ID+".md", makeNoteSerialized(note2ID, folderID, "Moved note", "Body", shareID))
	resp1 = getAPI(t, "api/items/root/delta?cursor="+cursor1, sess1.ID)
	expectStatus(t, resp1, 200)
	ownerSees := map[string]bool{}
	for _, it := range resp1.Map(t)["items"].([]any) {
		m := it.(map[string]any)
		ownerSees[m["item_name"].(string)+":"+valueToString(m["type"])] = true
	}
	if !ownerSees[note2ID+".md:1"] {
		t.Fatalf("owner should see create of recipient note: %v", ownerSees)
	}

	resp = putItemContent(t, sess2.ID, note2ID+".md", makeNoteSerialized(note2ID, newFolderID, "Moved note", "Body", ""))
	expectStatus(t, resp, 200)
	d1 = getAPI(t, "api/items/root/delta?cursor="+cursor1, sess1.ID)
	expectStatus(t, d1, 200)
	foundDelete := false
	for _, it := range d1.Map(t)["items"].([]any) {
		m := it.(map[string]any)
		if m["item_name"] == note2ID+".md" && apiToInt(m["type"]) == model.ChangeTypeDelete {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Fatalf("owner should see delete after recipient moved note out: %s", d1.Body)
	}

	noteItem, err := testServer.LoadItemByName(testServer.DB, user1.ID, note2ID+".md")
	if err != nil {
		t.Fatal(err)
	}
	if noteItem != nil {
		t.Fatalf("owner should have lost access to moved note")
	}
	movedItem, err := testServer.LoadItemByName(testServer.DB, user2.ID, note2ID+".md")
	if err != nil || movedItem == nil {
		t.Fatalf("recipient should keep moved note: %v %v", movedItem, err)
	}
	if movedItem.OwnerID != user2.ID {
		t.Fatalf("moved note owner = %s, want %s", movedItem.OwnerID, user2.ID)
	}
}

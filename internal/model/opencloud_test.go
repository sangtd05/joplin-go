package model

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"joplin-go/internal/apperr"
)

func newOpenCloudStub(t *testing.T, username, password string, onlyWebdav bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onlyWebdav && strings.HasPrefix(r.URL.Path, "/remote.php") {
			http.NotFound(w, r)
			return
		}
		validPath := r.URL.Path == "/remote.php/dav/files/"+username+"/" || r.URL.Path == "/webdav/"
		if !validPath {
			http.NotFound(w, r)
			return
		}
		if r.Method != "PROPFIND" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		u, p, ok := r.BasicAuth()
		if !ok || u != username || p != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(207)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOpenCloudAuth(t *testing.T) {
	resetModelTestDB(t)
	cfg := *testCfg
	cfg.AuthMode = "opencloud"
	cfg.AdminEmails = []string{"boss@example.com"}
	stub := newOpenCloudStub(t, "alice", "alice-secret", false)
	cfg.OpenCloudURL = stub.URL
	svc := New(testDB, &cfg)

	sess, err := svc.Authenticate(testDB, "alice", "alice-secret")
	if err != nil {
		t.Fatal(err)
	}
	if sess == nil || sess.ID == "" || sess.UserID == "" {
		t.Fatalf("session = %+v", sess)
	}
	user, err := svc.LoadUserByID(testDB, sess.UserID)
	if err != nil || user == nil {
		t.Fatalf("user = %v %v", user, err)
	}
	if user.Email != "alice@opencloud.local" || user.IsExternal != 1 || user.IsAdmin != 0 {
		t.Fatalf("user = %+v", user)
	}
	mappedID, ok, err := KVValue(testDB, "ocUser::alice")
	if err != nil || !ok || mappedID != user.ID {
		t.Fatalf("mapping = %q %v %v", mappedID, ok, err)
	}

	// Second login reuses the same local user
	sess2, err := svc.Authenticate(testDB, "alice", "alice-secret")
	if err != nil {
		t.Fatal(err)
	}
	if sess2.UserID != user.ID {
		t.Fatalf("user changed: %s vs %s", sess2.UserID, user.ID)
	}

	// Wrong password
	_, err = svc.Authenticate(testDB, "alice", "wrong")
	if apperr.HTTPCode(err) != 403 || !strings.Contains(err.Error(), "Invalid email or password") {
		t.Fatalf("wrong password err = %v", err)
	}

	// Email-form identifiers and admin list
	stubBoss := newOpenCloudStub(t, "boss@example.com", "boss-secret", true)
	cfgBoss := *testCfg
	cfgBoss.AuthMode = "opencloud"
	cfgBoss.AdminEmails = []string{"boss@example.com"}
	cfgBoss.OpenCloudURL = stubBoss.URL
	svcBoss := New(testDB, &cfgBoss)
	sessBoss, err := svcBoss.Authenticate(testDB, "boss@example.com", "boss-secret")
	if err != nil {
		t.Fatal(err)
	}
	boss, _ := svcBoss.LoadUserByID(testDB, sessBoss.UserID)
	if boss == nil || boss.Email != "boss@example.com" || boss.IsAdmin != 1 || boss.IsExternal != 1 {
		t.Fatalf("boss = %+v", boss)
	}

	// Disabled local account
	if _, err := testDB.Exec("UPDATE users SET enabled = 0 WHERE id = ?", user.ID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Authenticate(testDB, "alice", "alice-secret")
	if apperr.HTTPCode(err) != 403 || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled err = %v", err)
	}
	if _, err := testDB.Exec("UPDATE users SET enabled = 1 WHERE id = ?", user.ID); err != nil {
		t.Fatal(err)
	}

	// Unreachable OpenCloud => 503
	cfgDown := *testCfg
	cfgDown.AuthMode = "opencloud"
	cfgDown.OpenCloudURL = "http://127.0.0.1:1"
	svcDown := New(testDB, &cfgDown)
	_, err = svcDown.Authenticate(testDB, "alice", "alice-secret")
	if apperr.HTTPCode(err) != 503 {
		t.Fatalf("unreachable err = %v", err)
	}
}
